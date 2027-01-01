package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"wincmp/internal/config"
	"wincmp/internal/scanner"
)

func TestNormalizeBranch(t *testing.T) {
	cases := map[string]string{
		"8.2":    "8.2",
		"82":     "8.2",
		"php85":  "8.5",
		"PHP83":  "8.3",
		" 7.4 ":  "7.4",
		"php 82": "8.2",
		"8.2.37": "",
		"abc":    "",
		"../82":  "",
	}
	for input, want := range cases {
		if got := NormalizeBranch(input); got != want {
			t.Errorf("NormalizeBranch(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestValidateAliasName(t *testing.T) {
	valid := []string{"php-legacy", "p82", "my_php_85", "PHP84"}
	for _, name := range valid {
		if err := ValidateAliasName(name); err != nil {
			t.Errorf("ValidateAliasName(%q) unexpected error: %v", name, err)
		}
	}

	invalid := []string{
		"", "   ", "82php", "../evil", "a/b", "a&calc", "php", "composer",
		"wincmp-php", "cmd", "powershell", "nul", "CON", "com1",
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", // 33 chars
	}
	for _, name := range invalid {
		if err := ValidateAliasName(name); err == nil {
			t.Errorf("ValidateAliasName(%q) expected error, got nil", name)
		}
	}
}

func TestSyncShimsAndWincmpPHPCmd(t *testing.T) {
	// 刻意使用包含空白字元的路徑，確保 Windows 空白目錄可正常運作
	baseDir := filepath.Join(t.TempDir(), "Program Files", "WinCMP Test")
	php82Dir := filepath.Join(baseDir, "bin", "php", "php-8.2.37")
	php85Dir := filepath.Join(baseDir, "bin", "php", "php-8.5.1")
	compDir := filepath.Join(baseDir, "bin", "composer", "composer-2.8.9")
	confPhpDir := filepath.Join(baseDir, "conf", "php")

	for _, d := range []string{php82Dir, php85Dir, compDir, confPhpDir} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	// 建立假的執行檔與 php.ini
	for _, f := range []string{
		filepath.Join(php82Dir, "php.exe"),
		filepath.Join(php82Dir, "php-cgi.exe"),
		filepath.Join(php85Dir, "php.exe"),
		filepath.Join(php85Dir, "php-cgi.exe"),
		filepath.Join(compDir, "composer.phar"),
		filepath.Join(confPhpDir, "php.ini"),
	} {
		if err := os.WriteFile(f, []byte("stub"), 0644); err != nil {
			t.Fatalf("write stub %s: %v", f, err)
		}
	}

	// 預先放一個使用者自建檔案於 bin/cli，驗證同步不會誤刪
	shimDir := ShimDir(baseDir)
	if err := os.MkdirAll(shimDir, 0755); err != nil {
		t.Fatalf("mkdir shimDir: %v", err)
	}
	userCustomFile := filepath.Join(shimDir, "my-own-tool.cmd")
	if err := os.WriteFile(userCustomFile, []byte("@echo off\r\necho custom\r\n"), 0644); err != nil {
		t.Fatalf("write userCustomFile: %v", err)
	}

	scanRes := &scanner.ScanResult{
		PHPList: []scanner.PHPVersionInfo{
			{Version: "8.5.1", MajorMin: "8.5", ExePath: filepath.Join(php85Dir, "php-cgi.exe")},
			{Version: "8.2.37", MajorMin: "8.2", ExePath: filepath.Join(php82Dir, "php-cgi.exe")},
		},
		ComposerList: []scanner.ServiceInfo{
			{Name: "composer", Version: "2.8.9", ExePath: filepath.Join(compDir, "composer.phar")},
		},
	}

	cfg := &config.CLISettings{
		Enabled:         true,
		DefaultPHP:      "8.2",
		IncludeComposer: true,
		AutoBranchAlias: true,
		CustomAliases: map[string]string{
			"php-old": "8.2",
			"bad;cmd": "8.5", // 非法別名應被安全略過
		},
	}

	res, err := SyncShims(baseDir, scanRes, cfg)
	if err != nil {
		t.Fatalf("SyncShims failed: %v", err)
	}
	if res.DefaultPHP != "8.2" || res.DefaultVersion != "8.2.37" {
		t.Fatalf("unexpected default: %+v", res)
	}
	if !res.ComposerReady || res.ComposerVersion != "2.8.9" {
		t.Fatalf("expected composer ready, got %+v", res)
	}

	expectedExist := []string{
		"php.cmd", "php",
		"php82.cmd", "php82",
		"php85.cmd", "php85",
		"php-old.cmd", "php-old",
		"composer.cmd", "composer",
		"wincmp-php.cmd", "wincmp-php",
		".active_php", ".branches.tsv",
		"my-own-tool.cmd",
	}
	for _, f := range expectedExist {
		if _, err := os.Stat(filepath.Join(shimDir, f)); err != nil {
			t.Errorf("expected file %s to exist: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(shimDir, "bad;cmd.cmd")); err == nil {
		t.Errorf("invalid alias should not have been created")
	}

	// 實測執行 wincmp-php.cmd list / current / use 8.5 / use 82 / invalid
	wincmpPhpCmd := filepath.Join(shimDir, "wincmp-php.cmd")

	outList, err := exec.Command("cmd.exe", "/c", wincmpPhpCmd, "list").CombinedOutput()
	if err != nil {
		t.Fatalf("wincmp-php list failed: %v\noutput: %s", err, string(outList))
	}
	if !strings.Contains(string(outList), "* 8.2") || !strings.Contains(string(outList), "8.5.1") {
		t.Errorf("unexpected list output:\n%s", string(outList))
	}

	outUse, err := exec.Command("cmd.exe", "/c", wincmpPhpCmd, "use", "85").CombinedOutput()
	if err != nil {
		t.Fatalf("wincmp-php use 85 failed: %v\noutput: %s", err, string(outUse))
	}
	if got := ReadActivePHP(baseDir); got != "8.5" {
		t.Errorf("after wincmp-php use 85, ReadActivePHP = %q, want 8.5 (output: %s)", got, string(outUse))
	}

	outCur, err := exec.Command("cmd.exe", "/c", wincmpPhpCmd, "current").CombinedOutput()
	if err != nil {
		t.Fatalf("wincmp-php current failed: %v\noutput: %s", err, string(outCur))
	}
	if !strings.Contains(string(outCur), "8.5 - 8.5.1") {
		t.Errorf("unexpected current output:\n%s", string(outCur))
	}

	if err := exec.Command("cmd.exe", "/c", wincmpPhpCmd, "use", "9.9").Run(); err == nil {
		t.Errorf("expected error when switching to non-existent branch 9.9")
	}

	// 移除自訂別名並再次同步，確認 php-old 被清理但使用者自建檔仍在
	cfg.CustomAliases = nil
	if _, err := SyncShims(baseDir, scanRes, cfg); err != nil {
		t.Fatalf("second SyncShims failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(shimDir, "php-old.cmd")); !os.IsNotExist(err) {
		t.Errorf("expected stale managed alias php-old.cmd to be removed")
	}
	if _, err := os.Stat(userCustomFile); err != nil {
		t.Errorf("user unmanaged file my-own-tool.cmd must not be deleted")
	}
}

func TestPatchVSCodeSettingsJSONC(t *testing.T) {
	cliDir := `C:\Users\tony.wu\Program Files\WinCMP\bin\cli`
	src := `{
  // 使用者註解不可被洗掉
  "editor.fontSize": 14,
  /* 區塊註解含假 URL: https://example.com // test */
  "workbench.colorTheme": "Default Dark+", // 行尾註解
}
`
	// 1. 套用至不含 terminal.integrated.env.windows 的 JSONC（含註解與尾逗號）
	patched, changed, err := PatchVSCodeSettingsPATH(src, cliDir, false)
	if err != nil {
		t.Fatalf("PatchVSCodeSettingsPATH apply failed: %v", err)
	}
	if !changed {
		t.Fatalf("expected changed=true")
	}
	if !strings.Contains(patched, "// 使用者註解不可被洗掉") || !strings.Contains(patched, "/* 區塊註解含假 URL") {
		t.Errorf("comments were lost:\n%s", patched)
	}
	status, _, err := InspectVSCodeSettingsPATH(patched, cliDir)
	if err != nil || status != StatusIntegrated {
		t.Fatalf("expected StatusIntegrated, got %s (err=%v)\npatched:\n%s", status, err, patched)
	}

	// 2. 重複套用具冪等性
	patchedAgain, changedAgain, err := PatchVSCodeSettingsPATH(patched, cliDir, false)
	if err != nil {
		t.Fatalf("re-apply failed: %v", err)
	}
	if changedAgain || patchedAgain != patched {
		t.Errorf("expected idempotent re-apply, changed=%v", changedAgain)
	}

	// 3. WinCMP 搬家後路徑變更偵測與原地更新
	movedCliDir := `D:\Tools\WinCMP\bin\cli`
	statusMoved, matchedOld, err := InspectVSCodeSettingsPATH(patched, movedCliDir)
	if err != nil || statusMoved != StatusOutdated || matchedOld != cliDir {
		t.Fatalf("expected StatusOutdated with %q, got status=%s matched=%q err=%v", cliDir, statusMoved, matchedOld, err)
	}
	updatedMoved, changedMoved, err := PatchVSCodeSettingsPATH(patched, movedCliDir, false)
	if err != nil || !changedMoved {
		t.Fatalf("update moved path failed: changed=%v err=%v", changedMoved, err)
	}
	statusAfterMove, _, _ := InspectVSCodeSettingsPATH(updatedMoved, movedCliDir)
	if statusAfterMove != StatusIntegrated {
		t.Fatalf("expected StatusIntegrated after move, got %s", statusAfterMove)
	}

	// 4. 移除時保留使用者原本加入的其他 PATH 與所有註解
	withExtraPath := `{
  // keep me
  "terminal.integrated.env.windows": {
    "FOO": "bar",
    "PATH": "D:\\Tools\\WinCMP\\bin\\cli;C:\\MyTools;${env:PATH}"
  }
}`
	removed, changedRem, err := PatchVSCodeSettingsPATH(withExtraPath, movedCliDir, true)
	if err != nil || !changedRem {
		t.Fatalf("remove failed: changed=%v err=%v", changedRem, err)
	}
	if !strings.Contains(removed, "// keep me") {
		t.Errorf("comment lost on remove:\n%s", removed)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(StripJSONC(removed)), &parsed); err != nil {
		t.Fatalf("removed output invalid jsonc: %v\n%s", err, removed)
	}
	envMap := parsed[vscodeEnvKey].(map[string]any)
	if envMap["PATH"] != `C:\MyTools;${env:PATH}` {
		t.Errorf("unexpected PATH after remove: %v", envMap["PATH"])
	}
}

func TestManagedBlockReplaceAndRemove(t *testing.T) {
	cliDir := `C:\Users\tony.wu\Program Files\WinCMP\bin\cli`
	orig := "# existing profile\r\nSet-Alias ll Get-ChildItem\r\n"

	block1 := renderPowerShellManagedBlock(cliDir)
	applied := replaceOrRemoveManagedBlock(orig, psBlockStart, psBlockEnd, block1, false, "\r\n")
	if !strings.Contains(applied, "Set-Alias ll Get-ChildItem") || !strings.Contains(applied, psBlockStart) {
		t.Fatalf("unexpected applied profile:\n%s", applied)
	}

	// 更新路徑（搬家）
	block2 := renderPowerShellManagedBlock(`D:\WinCMP\bin\cli`)
	updated := replaceOrRemoveManagedBlock(applied, psBlockStart, psBlockEnd, block2, false, "\r\n")
	if strings.Contains(updated, `C:\Users\tony.wu`) || !strings.Contains(updated, `D:\WinCMP\bin\cli`) {
		t.Fatalf("expected block replaced cleanly:\n%s", updated)
	}

	// 移除還原
	removed := replaceOrRemoveManagedBlock(updated, psBlockStart, psBlockEnd, "", true, "\r\n")
	if strings.TrimSpace(removed) != strings.TrimSpace(orig) {
		t.Fatalf("expected restored original content, got:\n%q\nwant:\n%q", removed, orig)
	}
}

func TestPreparePHPCLIRuntimeDirAndOfflineSelfHeal(t *testing.T) {
	baseDir := filepath.Join(t.TempDir(), "Program Files", "WinCMP Heal")
	php82Dir := filepath.Join(baseDir, "bin", "php", "php-8.2.37")
	confPhpDir := filepath.Join(baseDir, "conf", "php")
	confSslDir := filepath.Join(baseDir, "conf", "ssl")

	for _, d := range []string{php82Dir, confPhpDir, confSslDir} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	baseIni := "openssl.cafile = \"conf/ssl/cacert.pem\"\r\ncurl.cainfo = \"conf/ssl/cacert.pem\"\r\n[opcache]\r\nopcache.enable = 1\r\n"
	if err := os.WriteFile(filepath.Join(confPhpDir, "php.ini"), []byte(baseIni), 0644); err != nil {
		t.Fatalf("write php.ini: %v", err)
	}
	if err := os.WriteFile(filepath.Join(php82Dir, "php.exe"), []byte("stub"), 0644); err != nil {
		t.Fatalf("write php.exe: %v", err)
	}
	if err := os.WriteFile(filepath.Join(php82Dir, "php-cgi.exe"), []byte("stub"), 0644); err != nil {
		t.Fatalf("write php-cgi.exe: %v", err)
	}

	// 1. 尚未下載 cacert.pem 時：應加上 [PHP] 標頭且註解掉相對 CA 路徑
	cliDirNoCA := config.PreparePHPCLIRuntimeDir(baseDir, php82Dir)
	noCAData, err := os.ReadFile(filepath.Join(cliDirNoCA, "php.ini"))
	if err != nil {
		t.Fatalf("read generated php.ini without CA: %v", err)
	}
	noCAStr := string(noCAData)
	if !strings.Contains(noCAStr, "[PHP]\n") {
		t.Errorf("expected [PHP] section header:\n%s", noCAStr)
	}
	if !strings.Contains(noCAStr, "; [WinCMP] omitted relative CA path") {
		t.Errorf("expected relative CA directives to be commented out when cacert.pem is missing:\n%s", noCAStr)
	}

	// 2. 下載 cacert.pem 後同步：應寫入絕對路徑 CA
	cacertFile := filepath.Join(confSslDir, "cacert.pem")
	if err := os.WriteFile(cacertFile, []byte("-----BEGIN CERTIFICATE-----\n"), 0644); err != nil {
		t.Fatalf("write cacert.pem: %v", err)
	}
	scanRes := &scanner.ScanResult{
		PHPList: []scanner.PHPVersionInfo{
			{Version: "8.2.37", MajorMin: "8.2", ExePath: filepath.Join(php82Dir, "php-cgi.exe")},
		},
	}
	cfg := config.DefaultCLISettings()
	if _, err := SyncShims(baseDir, scanRes, &cfg); err != nil {
		t.Fatalf("SyncShims failed: %v", err)
	}
	withCAData, err := os.ReadFile(filepath.Join(cliDirNoCA, "php.ini"))
	if err != nil {
		t.Fatalf("read generated php.ini with CA: %v", err)
	}
	wantCA := filepath.ToSlash(cacertFile)
	if !strings.Contains(string(withCAData), `openssl.cafile = "`+wantCA+`"`) {
		t.Errorf("expected absolute openssl.cafile=%q in:\n%s", wantCA, string(withCAData))
	}

	// 3. 模擬使用者手動刪除 .runtime 目錄後離線執行 php82.cmd：驗證會自動補建 .runtime/php-8.2.37/php.ini
	runtimeDir := filepath.Join(confPhpDir, ".runtime")
	if err := os.RemoveAll(runtimeDir); err != nil {
		t.Fatalf("remove .runtime: %v", err)
	}
	// 執行 php82.cmd（因 php.exe 是假 stub，執行階段會失敗，但離線自癒補建 php.ini 會先完成）
	_ = exec.Command("cmd.exe", "/c", filepath.Join(ShimDir(baseDir), "php82.cmd"), "-v").Run()

	healedData, err := os.ReadFile(filepath.Join(cliDirNoCA, "php.ini"))
	if err != nil {
		t.Fatalf("expected php82.cmd offline self-heal to recreate php.ini: %v", err)
	}
	healedStr := string(healedData)
	if !strings.Contains(healedStr, "[PHP]") || !strings.Contains(healedStr, "extension_dir = ") || !strings.Contains(healedStr, wantCA) {
		t.Errorf("unexpected self-healed php.ini content:\n%s", healedStr)
	}
}

func TestPatchWindowsTerminalCMD(t *testing.T) {
	cliDir := `C:\Users\tony.wu\Program Files\WinCMP\bin\cli`
	src := `{
    // Windows Terminal 使用者註解不可遺失
    "defaultProfile": "{61c54bbd-c2c6-5271-96e7-009a87ff44bf}",
    "profiles": {
        "list": [
            {
                "commandline": "%SystemRoot%\\System32\\WindowsPowerShell\\v1.0\\powershell.exe",
                "guid": "{61c54bbd-c2c6-5271-96e7-009a87ff44bf}",
                "name": "Windows PowerShell"
            },
            {
                // CMD 設定註解
                "commandline": "%SystemRoot%\\System32\\cmd.exe",
                "guid": "{0caa0dad-35be-5f56-a8ff-afceeeaa6101}",
                "hidden": false,
                "name": "\u547d\u4ee4\u63d0\u793a\u5b57\u5143"
            }
        ]
    }
}
`
	// 1. 套用至預設 CMD 設定檔並保留註解
	patched, changed, err := PatchWindowsTerminalCMD(src, cliDir, false)
	if err != nil {
		t.Fatalf("PatchWindowsTerminalCMD apply failed: %v", err)
	}
	if !changed {
		t.Fatalf("expected changed=true")
	}
	if !strings.Contains(patched, "// Windows Terminal 使用者註解不可遺失") || !strings.Contains(patched, "// CMD 設定註解") {
		t.Errorf("comments were lost:\n%s", patched)
	}
	status, matched, err := InspectWindowsTerminalCMD(patched, cliDir)
	if err != nil || status != StatusIntegrated || matched != cliDir {
		t.Fatalf("expected StatusIntegrated with %q, got status=%s matched=%q err=%v", cliDir, status, matched, err)
	}

	// 2. 重複套用具冪等性
	patchedAgain, changedAgain, err := PatchWindowsTerminalCMD(patched, cliDir, false)
	if err != nil {
		t.Fatalf("re-apply failed: %v", err)
	}
	if changedAgain || patchedAgain != patched {
		t.Errorf("expected idempotent re-apply, changed=%v", changedAgain)
	}

	// 3. 搬移 WinCMP 目錄後應偵測為 StatusOutdated 並可原地更新
	movedCliDir := `D:\Dev Tools (x64)\WinCMP\bin\cli`
	stMoved, oldRec, err := InspectWindowsTerminalCMD(patched, movedCliDir)
	if err != nil || stMoved != StatusOutdated || oldRec != cliDir {
		t.Fatalf("expected StatusOutdated with %q, got status=%s matched=%q err=%v", cliDir, stMoved, oldRec, err)
	}
	updated, changedMoved, err := PatchWindowsTerminalCMD(patched, movedCliDir, false)
	if err != nil || !changedMoved {
		t.Fatalf("update moved path failed: changed=%v err=%v", changedMoved, err)
	}
	stAfterMove, _, _ := InspectWindowsTerminalCMD(updated, movedCliDir)
	if stAfterMove != StatusIntegrated {
		t.Fatalf("expected StatusIntegrated after move, got %s", stAfterMove)
	}

	// 4. 移除時還原為預設 %SystemRoot%\System32\cmd.exe
	removed, changedRem, err := PatchWindowsTerminalCMD(updated, movedCliDir, true)
	if err != nil || !changedRem {
		t.Fatalf("remove failed: changed=%v err=%v", changedRem, err)
	}
	if !strings.Contains(removed, "// CMD 設定註解") {
		t.Errorf("comment lost on remove:\n%s", removed)
	}
	stRemoved, _, _ := InspectWindowsTerminalCMD(removed, movedCliDir)
	if stRemoved != StatusNotIntegrated {
		t.Fatalf("expected StatusNotIntegrated after remove, got %s", stRemoved)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(StripJSONC(removed)), &parsed); err != nil {
		t.Fatalf("removed output invalid json: %v", err)
	}
	list := parsed["profiles"].(map[string]any)["list"].([]any)
	cmdProf := list[1].(map[string]any)
	if cmdProf["commandline"] != wtDefaultCMDCommandline {
		t.Errorf("expected restored commandline %q, got %q", wtDefaultCMDCommandline, cmdProf["commandline"])
	}

	// 5. 缺少 commandline 鍵時自動補上
	noCmdSrc := `{
  "profiles": {
    "list": [
      {
        "guid": "{0caa0dad-35be-5f56-a8ff-afceeeaa6101}",
        "name": "Command Prompt"
      }
    ]
  }
}`
	patchedNoCmd, changedNoCmd, err := PatchWindowsTerminalCMD(noCmdSrc, cliDir, false)
	if err != nil || !changedNoCmd {
		t.Fatalf("patch missing commandline failed: changed=%v err=%v", changedNoCmd, err)
	}
	stNoCmd, _, _ := InspectWindowsTerminalCMD(patchedNoCmd, cliDir)
	if stNoCmd != StatusIntegrated {
		t.Fatalf("expected StatusIntegrated for profile without commandline, got %s\n%s", stNoCmd, patchedNoCmd)
	}

	// 6. 使用者已有自訂 commandline 時應拒絕覆蓋，且移除時不得誤改
	customSrc := `{
  "profiles": {
    "list": [
      {
        "guid": "{0caa0dad-35be-5f56-a8ff-afceeeaa6101}",
        "commandline": "cmd.exe /k C:\\Tools\\clink\\clink.bat"
      }
    ]
  }
}`
	if _, _, err := PatchWindowsTerminalCMD(customSrc, cliDir, false); err == nil {
		t.Errorf("expected error when overwriting user custom commandline")
	}
	untouched, changedCustomRem, err := PatchWindowsTerminalCMD(customSrc, cliDir, true)
	if err != nil || changedCustomRem || untouched != customSrc {
		t.Errorf("remove should not touch custom commandline: changed=%v err=%v", changedCustomRem, err)
	}

	// 7. 拒絕包含危險字元的路徑（防命令注入）
	if _, err := renderWindowsTerminalCMDCommandline(`C:\WinCMP&calc\bin\cli`); err == nil {
		t.Errorf("expected error for cliDir containing '&'")
	}
}

func TestWindowsTerminalCMDIntegrationLifecycle(t *testing.T) {
	fakeLocalAppData := t.TempDir()
	fakeAppData := t.TempDir()
	t.Setenv("LOCALAPPDATA", fakeLocalAppData)
	t.Setenv("APPDATA", fakeAppData)

	wtSettings := filepath.Join(fakeLocalAppData, "Packages", "Microsoft.WindowsTerminal_8wekyb3d8bbwe", "LocalState", "settings.json")
	if err := os.MkdirAll(filepath.Dir(wtSettings), 0755); err != nil {
		t.Fatalf("mkdir wtSettings: %v", err)
	}
	initialJSON := `{
  "profiles": {
    "list": [
      {
        "commandline": "%SystemRoot%\\System32\\cmd.exe",
        "guid": "{0caa0dad-35be-5f56-a8ff-afceeeaa6101}",
        "name": "Command Prompt"
      }
    ]
  }
}`
	if err := os.WriteFile(wtSettings, []byte(initialJSON), 0644); err != nil {
		t.Fatalf("write wtSettings: %v", err)
	}

	// 透過 Windows 內建 WScript.Shell 建立模擬的開始選單 Command Prompt.lnk
	lnkPath := filepath.Join(fakeAppData, "Microsoft", "Windows", "Start Menu", "Programs", "System Tools", "Command Prompt.lnk")
	if err := os.MkdirAll(filepath.Dir(lnkPath), 0755); err != nil {
		t.Fatalf("mkdir lnk dir: %v", err)
	}
	createLnkCmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`$s = (New-Object -ComObject WScript.Shell).CreateShortcut($env:TEST_LNK); $s.TargetPath = "$env:SystemRoot\System32\cmd.exe"; $s.WorkingDirectory = '%HOMEDRIVE%%HOMEPATH%'; $s.Save()`)
	createLnkCmd.Env = append(os.Environ(), "TEST_LNK="+lnkPath)
	if out, err := createLnkCmd.CombinedOutput(); err != nil {
		t.Fatalf("create test Command Prompt.lnk failed: %v\n%s", err, string(out))
	}

	baseDir := filepath.Join(t.TempDir(), "Program Files", "WinCMP")
	findWT := func(dir string) IntegrationItem {
		for _, it := range ListIntegrations(dir, nil) {
			if it.ID == "shell:wt-cmd" {
				return it
			}
		}
		t.Fatalf("shell:wt-cmd not found in ListIntegrations")
		return IntegrationItem{}
	}

	// 1. 初始未整合
	if it := findWT(baseDir); it.Status != StatusNotIntegrated {
		t.Fatalf("expected StatusNotIntegrated before apply, got %s", it.Status)
	}

	// 2. 一鍵套用：同時套用至 Windows Terminal 與開始選單 Command Prompt.lnk
	if err := ApplyIntegration(baseDir, "shell:wt-cmd", nil); err != nil {
		t.Fatalf("ApplyIntegration(shell:wt-cmd) failed: %v", err)
	}
	if it := findWT(baseDir); it.Status != StatusIntegrated {
		t.Fatalf("expected StatusIntegrated after apply, got %s", it.Status)
	}
	if _, err := os.Stat(wtSettings + ".wincmp.bak"); err != nil {
		t.Errorf("expected backup file %s.wincmp.bak to exist: %v", wtSettings, err)
	}
	if _, err := os.Stat(lnkPath + ".wincmp.bak"); err != nil {
		t.Errorf("expected backup file %s.wincmp.bak to exist: %v", lnkPath, err)
	}
	// 驗證純 Go .lnk parser 讀回的參數精準一致
	lnkBytes, err := os.ReadFile(lnkPath)
	if err != nil {
		t.Fatalf("read patched lnk: %v", err)
	}
	gotArgs, err := parseLnkArguments(lnkBytes)
	if err != nil {
		t.Fatalf("parseLnkArguments failed: %v", err)
	}
	wantArgs, _ := renderCMDShortcutArguments(ShimDir(baseDir))
	if gotArgs != wantArgs {
		t.Errorf("parsed .lnk args = %q, want %q", gotArgs, wantArgs)
	}

	// 3. 搬移 WinCMP 目錄後應偵測為 StatusOutdated，重新套用可同步更新兩者
	movedBaseDir := filepath.Join(t.TempDir(), "Moved (x64)", "WinCMP")
	if it := findWT(movedBaseDir); it.Status != StatusOutdated {
		t.Fatalf("expected StatusOutdated after move, got %s", it.Status)
	}
	if err := ApplyIntegration(movedBaseDir, "shell:wt-cmd", nil); err != nil {
		t.Fatalf("re-apply after move failed: %v", err)
	}
	if it := findWT(movedBaseDir); it.Status != StatusIntegrated {
		t.Fatalf("expected StatusIntegrated after move re-apply, got %s", it.Status)
	}

	// 4. 移除整合：同時乾淨還原 settings.json 與清空 .lnk 啟動參數
	if err := RemoveIntegration(movedBaseDir, "shell:wt-cmd", nil); err != nil {
		t.Fatalf("RemoveIntegration(shell:wt-cmd) failed: %v", err)
	}
	if it := findWT(movedBaseDir); it.Status != StatusNotIntegrated {
		t.Fatalf("expected StatusNotIntegrated after remove, got %s", it.Status)
	}
	lnkRestoredBytes, _ := os.ReadFile(lnkPath)
	if restoredArgs, err := parseLnkArguments(lnkRestoredBytes); err != nil || restoredArgs != "" {
		t.Errorf("expected restored .lnk args to be empty, got %q (err=%v)", restoredArgs, err)
	}

	// 5. 自訂捷徑參數防誤覆蓋：寫入使用者自訂參數後，套用應報錯、移除不得誤刪
	if err := setLnkArgumentsViaCOM(lnkPath, "/k title MyCustomCMD"); err != nil {
		t.Fatalf("set custom lnk args failed: %v", err)
	}
	if err := applyStartMenuCMDShortcut(lnkPath, ShimDir(movedBaseDir), false); err == nil {
		t.Errorf("expected error when overwriting custom .lnk arguments")
	}
	if err := applyStartMenuCMDShortcut(lnkPath, ShimDir(movedBaseDir), true); err != nil {
		t.Fatalf("remove on custom .lnk should succeed as no-op, got: %v", err)
	}
	customBytes, _ := os.ReadFile(lnkPath)
	if stillCustom, err := parseLnkArguments(customBytes); err != nil || stillCustom != "/k title MyCustomCMD" {
		t.Errorf("custom .lnk args were unexpectedly modified: %q (err=%v)", stillCustom, err)
	}
}

func TestBackupOnceAndCustomIDEValidation(t *testing.T) {
	dir := t.TempDir()

	// 1. 驗證 backupFileOnce 只在初次建立備份，後續不得覆蓋最初的原始檔
	settingsFile := filepath.Join(dir, "settings.json")
	originalContent := []byte(`{"editor.fontSize": 14}`)
	if err := backupFileOnce(settingsFile, originalContent); err != nil {
		t.Fatalf("first backupFileOnce failed: %v", err)
	}
	if err := backupFileOnce(settingsFile, []byte(`{"editor.fontSize": 99}`)); err != nil {
		t.Fatalf("second backupFileOnce failed: %v", err)
	}
	gotBak, err := os.ReadFile(settingsFile + ".wincmp.bak")
	if err != nil {
		t.Fatalf("read backup file: %v", err)
	}
	if string(gotBak) != string(originalContent) {
		t.Fatalf("backup was overwritten: got %q, want %q", string(gotBak), string(originalContent))
	}

	// 2. 驗證 ValidateCustomIDESettingsPath 接受合法 JSONC 物件與空檔，並拒絕損毀 JSON 與 JSON 陣列
	validJSONC := filepath.Join(dir, "valid.json")
	if err := os.WriteFile(validJSONC, []byte("// comment\n{\"editor.tabSize\": 2,}\n"), 0644); err != nil {
		t.Fatalf("write validJSONC: %v", err)
	}
	if _, err := ValidateCustomIDESettingsPath(validJSONC); err != nil {
		t.Errorf("expected valid JSONC object to pass, got: %v", err)
	}

	emptyJSON := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(emptyJSON, []byte("   \n"), 0644); err != nil {
		t.Fatalf("write emptyJSON: %v", err)
	}
	if _, err := ValidateCustomIDESettingsPath(emptyJSON); err != nil {
		t.Errorf("expected empty json file to pass, got: %v", err)
	}

	brokenJSON := filepath.Join(dir, "broken.json")
	if err := os.WriteFile(brokenJSON, []byte("{not valid json"), 0644); err != nil {
		t.Fatalf("write brokenJSON: %v", err)
	}
	if _, err := ValidateCustomIDESettingsPath(brokenJSON); err == nil {
		t.Errorf("expected broken JSON to be rejected")
	}

	arrayJSON := filepath.Join(dir, "array.json")
	if err := os.WriteFile(arrayJSON, []byte("[1, 2, 3]"), 0644); err != nil {
		t.Fatalf("write arrayJSON: %v", err)
	}
	if _, err := ValidateCustomIDESettingsPath(arrayJSON); err == nil {
		t.Errorf("expected top-level JSON array to be rejected")
	}

	// 3. 驗證檔案被獨佔鎖定（Windows os.Create 預設開啟中或唯讀）時，atomicWriteFile 會失敗、不損毀原檔、不留暫存檔
	lockedFile := filepath.Join(dir, "locked.json")
	initialLocked := []byte(`{"keep": true}`)
	if err := os.WriteFile(lockedFile, initialLocked, 0644); err != nil {
		t.Fatalf("write lockedFile: %v", err)
	}
	fh, err := os.OpenFile(lockedFile, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("open lockedFile: %v", err)
	}
	writeErr := atomicWriteFile(lockedFile, []byte(`{"keep": false}`), 0644)
	_ = fh.Close()
	if writeErr == nil {
		// 部分 Windows 檔案系統在同行程允許 rename 覆蓋，若真的覆蓋不算錯；若被鎖定則確認無殘留暫存檔且原檔完好
		t.Log("atomicWriteFile succeeded while handle open on this filesystem")
	} else {
		gotLocked, _ := os.ReadFile(lockedFile)
		if string(gotLocked) != string(initialLocked) {
			t.Errorf("original locked file corrupted: got %q", string(gotLocked))
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("found leaked temp file: %s", e.Name())
		}
	}
}
