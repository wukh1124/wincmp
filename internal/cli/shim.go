package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"wincmp/internal/config"
	"wincmp/internal/i18n"
	"wincmp/internal/scanner"
)

const (
	// ManagedHeaderCmd 標記由 WinCMP 自動產生與管理的 Windows CMD Shim
	ManagedHeaderCmd = ":: WinCMP CLI Managed Shim (auto-generated, do not edit manually)"
	// ManagedHeaderSh 標記由 WinCMP 自動產生與管理的 POSIX Shell Shim (Git Bash / MSYS2)
	ManagedHeaderSh = "# WinCMP CLI Managed Shim (auto-generated, do not edit manually)"

	activePHPFileName = ".active_php"
	branchesFileName  = ".branches.tsv"
)

// aliasNamePattern 限制自訂別名只能以英文字母開頭，僅含英數字、連字號與底線，長度 1~32
var aliasNamePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,31}$`)

// branchPattern 驗證 Major.Minor 格式（如 "8.2", "8.5"）
var branchPattern = regexp.MustCompile(`^\d+\.\d+$`)

// reservedAliasNames 禁止與系統指令、WinCMP 核心命令或 Windows 裝置名稱衝突
var reservedAliasNames = map[string]bool{
	"php": true, "composer": true, "wincmp": true, "wincmp-php": true,
	"node": true, "npm": true, "npx": true, "bun": true,
	"cmd": true, "powershell": true, "pwsh": true, "bash": true, "sh": true,
	"git": true, "where": true, "set": true, "exit": true, "call": true,
	"net": true, "reg": true, "sc": true, "taskkill": true, "curl": true, "ssh": true,
	"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true,
	"com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true,
	"lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true,
}

// PHPBranchInfo 描述已就緒可用於 CLI 的單一 PHP 分支
type PHPBranchInfo struct {
	MajorMin    string `json:"major_min"`    // 主次版本 (如 "8.2")
	Version     string `json:"version"`      // 實際最新 Patch 版本 (如 "8.2.37")
	BranchAlias string `json:"branch_alias"` // 自動分支別名 (如 "php82")
	PHPDir      string `json:"php_dir"`      // PHP 目錄絕對路徑
	PHPExe      string `json:"php_exe"`      // php.exe 絕對路徑
	PHPRCDir    string `json:"phprc_dir"`    // 該版本專屬 CLI php.ini 目錄 (.runtime/php-x.y.z)
	IsDefault   bool   `json:"is_default"`   // 是否為目前 CLI 預設版本
}

// AliasEntry 描述一個生效的 CLI 別名
type AliasEntry struct {
	Name      string `json:"name"`       // 指令名稱 (如 "php82", "php-legacy")
	MajorMin  string `json:"major_min"`  // 對應 PHP 分支 (如 "8.2")
	Version   string `json:"version"`    // 實際對應 Patch 版本 (如 "8.2.37")
	IsAuto    bool   `json:"is_auto"`    // true 表示自動分支別名，false 表示使用者自訂別名
}

// SyncResult 回傳本次 Shim 同步的摘要結果
type SyncResult struct {
	ShimDir         string          `json:"shim_dir"`
	DefaultPHP      string          `json:"default_php"`
	DefaultVersion  string          `json:"default_version"`
	Branches        []PHPBranchInfo `json:"branches"`
	Aliases         []AliasEntry    `json:"aliases"`
	ComposerReady   bool            `json:"composer_ready"`
	ComposerVersion string          `json:"composer_version"`
	GeneratedFiles  []string        `json:"generated_files"`
}

// ShimDir 回傳 WinCMP 本體內的 CLI Shim 固定目錄 (<baseDir>/bin/cli)
func ShimDir(baseDir string) string {
	return filepath.Join(baseDir, "bin", "cli")
}

// ActivePHPFile 回傳目前生效預設 PHP 分支的狀態檔路徑
func ActivePHPFile(baseDir string) string {
	return filepath.Join(ShimDir(baseDir), activePHPFileName)
}

// BranchAliasName 依 Major.Minor 產生標準分支別名，如 "8.2" -> "php82"
func BranchAliasName(majorMin string) string {
	clean := strings.TrimSpace(majorMin)
	if !branchPattern.MatchString(clean) {
		return ""
	}
	return "php" + strings.ReplaceAll(clean, ".", "")
}

// NormalizeBranch 將 "8.5"、"85"、"php85"、"PHP 8.5" 等輸入正規化為 "8.5"；格式不符則回傳空字串
func NormalizeBranch(input string) string {
	s := strings.ToLower(strings.TrimSpace(input))
	s = strings.TrimPrefix(s, "php")
	s = strings.TrimSpace(s)
	if branchPattern.MatchString(s) {
		return s
	}
	// 支援兩位數純數字縮寫，如 "82" -> "8.2", "85" -> "8.5"
	if len(s) == 2 && s[0] >= '0' && s[0] <= '9' && s[1] >= '0' && s[1] <= '9' {
		return string(s[0]) + "." + string(s[1])
	}
	return ""
}

// ValidateAliasName 嚴格驗證自訂別名格式與保留字，防範命令注入與路徑遍歷
func ValidateAliasName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return fmt.Errorf("%s", i18n.T("別名名稱不能為空"))
	}
	if !aliasNamePattern.MatchString(trimmed) {
		return fmt.Errorf("%s", i18n.T("別名必須以英文字母開頭，且僅能包含英數字、連字號(-)與底線(_)，最長 32 字元"))
	}
	lower := strings.ToLower(trimmed)
	if reservedAliasNames[lower] {
		return fmt.Errorf("%s", i18n.Tfmt("別名 '%s' 為系統或 WinCMP 保留指令，請改用其他名稱", trimmed))
	}
	return nil
}

// ReadActivePHP 讀取 bin/cli/.active_php 中記錄的預設 PHP 分支（例如經由終端 wincmp-php use 切換的值）
func ReadActivePHP(baseDir string) string {
	data, err := os.ReadFile(ActivePHPFile(baseDir))
	if err != nil {
		return ""
	}
	return NormalizeBranch(string(data))
}

// CollectPHPBranches 從掃描結果整理所有具備 php.exe 的 CLI 可用 PHP 分支
func CollectPHPBranches(baseDir string, scanRes *scanner.ScanResult) []PHPBranchInfo {
	if scanRes == nil || len(scanRes.PHPList) == 0 {
		return nil
	}

	branches := make([]PHPBranchInfo, 0, len(scanRes.PHPList))
	for _, info := range scanRes.PHPList {
		phpDir := filepath.Dir(info.ExePath)
		phpExe := filepath.Join(phpDir, "php.exe")
		if stat, err := os.Stat(phpExe); err != nil || stat.IsDir() {
			continue
		}
		majorMin := strings.TrimSpace(info.MajorMin)
		if !branchPattern.MatchString(majorMin) {
			continue
		}
		phprcDir := config.PreparePHPCLIRuntimeDir(baseDir, phpDir)
		branches = append(branches, PHPBranchInfo{
			MajorMin:    majorMin,
			Version:     info.Version,
			BranchAlias: BranchAliasName(majorMin),
			PHPDir:      phpDir,
			PHPExe:      phpExe,
			PHPRCDir:    phprcDir,
		})
	}
	return branches
}

// SyncShims 依據掃描結果與設定，原子同步 <baseDir>/bin/cli 下的所有受管 Shim 檔案
// 僅清理帶有 WinCMP Managed Header 的過期檔案，不影響使用者手動放入的其他檔案
func SyncShims(baseDir string, scanRes *scanner.ScanResult, cfg *config.CLISettings) (*SyncResult, error) {
	if cfg == nil {
		def := config.DefaultCLISettings()
		cfg = &def
	}

	shimDir := ShimDir(baseDir)
	res := &SyncResult{
		ShimDir:  shimDir,
		Branches: CollectPHPBranches(baseDir, scanRes),
	}

	if !cfg.Enabled {
		// 若使用者停用 CLI Shim，清理既有的 WinCMP 受管檔案，保持乾淨狀態
		_ = cleanupManagedFiles(shimDir, map[string]bool{})
		return res, nil
	}

	if err := os.MkdirAll(shimDir, 0755); err != nil {
		return nil, fmt.Errorf("無法建立 CLI Shim 目錄 %s: %w", shimDir, err)
	}

	branchMap := make(map[string]*PHPBranchInfo, len(res.Branches))
	for i := range res.Branches {
		branchMap[res.Branches[i].MajorMin] = &res.Branches[i]
	}

	// 決定生效的預設 PHP 分支：優先採用設定值；無效或已卸載時自動回退至最新已安裝分支
	defaultBranch := NormalizeBranch(cfg.DefaultPHP)
	if defaultBranch == "" || branchMap[defaultBranch] == nil {
		if len(res.Branches) > 0 {
			defaultBranch = res.Branches[0].MajorMin
		} else {
			defaultBranch = ""
		}
	}
	res.DefaultPHP = defaultBranch
	if b := branchMap[defaultBranch]; b != nil {
		b.IsDefault = true
		res.DefaultVersion = b.Version
	}

	expectedFiles := make(map[string]bool)
	writeManaged := func(fileName string, content string) error {
		expectedFiles[strings.ToLower(fileName)] = true
		targetPath := filepath.Join(shimDir, fileName)
		if existing, err := os.ReadFile(targetPath); err == nil && string(existing) == content {
			return nil
		}
		return atomicWriteFile(targetPath, []byte(content), 0755)
	}

	// 1. 寫入內部狀態檔 (.active_php 與 .branches.tsv)
	if defaultBranch != "" {
		expectedFiles[strings.ToLower(activePHPFileName)] = true
		if err := atomicWriteFile(filepath.Join(shimDir, activePHPFileName), []byte(defaultBranch+"\n"), 0644); err != nil {
			return nil, fmt.Errorf("寫入 %s 失敗: %w", activePHPFileName, err)
		}

		expectedFiles[strings.ToLower(branchesFileName)] = true
		if err := atomicWriteFile(filepath.Join(shimDir, branchesFileName), []byte(renderBranchesTSV(res.Branches)), 0644); err != nil {
			return nil, fmt.Errorf("寫入 %s 失敗: %w", branchesFileName, err)
		}

		// 2. 產生預設 php 與切換工具 wincmp-php
		if err := writeManaged("php.cmd", renderDefaultPHPCmd(baseDir)); err != nil {
			return nil, err
		}
		if err := writeManaged("php", renderDefaultPHPSh(baseDir)); err != nil {
			return nil, err
		}
		if err := writeManaged("wincmp-php.cmd", renderWincmpPHPCmd()); err != nil {
			return nil, err
		}
		if err := writeManaged("wincmp-php", renderWincmpPHPSh()); err != nil {
			return nil, err
		}
	}

	// 3. 產生自動分支別名 (php82, php83, php85...)
	usedAliasLower := make(map[string]bool)
	if cfg.AutoBranchAlias {
		for _, b := range res.Branches {
			if b.BranchAlias == "" {
				continue
			}
			lower := strings.ToLower(b.BranchAlias)
			usedAliasLower[lower] = true
			if err := writeManaged(b.BranchAlias+".cmd", renderDirectPHPCmd(baseDir, b)); err != nil {
				return nil, err
			}
			if err := writeManaged(b.BranchAlias, renderDirectPHPSh(baseDir, b)); err != nil {
				return nil, err
			}
			res.Aliases = append(res.Aliases, AliasEntry{
				Name:     b.BranchAlias,
				MajorMin: b.MajorMin,
				Version:  b.Version,
				IsAuto:   true,
			})
		}
	}

	// 4. 產生使用者自訂別名（排序確保輸出穩定，忽略不合法或對應不存在分支的條目）
	if len(cfg.CustomAliases) > 0 {
		customKeys := make([]string, 0, len(cfg.CustomAliases))
		for name := range cfg.CustomAliases {
			customKeys = append(customKeys, name)
		}
		sort.Strings(customKeys)

		for _, rawName := range customKeys {
			name := strings.TrimSpace(rawName)
			if err := ValidateAliasName(name); err != nil {
				continue
			}
			lower := strings.ToLower(name)
			if usedAliasLower[lower] {
				continue
			}
			targetBranch := NormalizeBranch(cfg.CustomAliases[rawName])
			b := branchMap[targetBranch]
			if b == nil {
				continue
			}
			usedAliasLower[lower] = true
			if err := writeManaged(name+".cmd", renderDirectPHPCmd(baseDir, *b)); err != nil {
				return nil, err
			}
			if err := writeManaged(name, renderDirectPHPSh(baseDir, *b)); err != nil {
				return nil, err
			}
			res.Aliases = append(res.Aliases, AliasEntry{
				Name:     name,
				MajorMin: b.MajorMin,
				Version:  b.Version,
				IsAuto:   false,
			})
		}
	}

	// 5. 若啟用 IncludeComposer 且本機已安裝 Composer + PHP，同步建立 composer shim
	if cfg.IncludeComposer && defaultBranch != "" && scanRes != nil && len(scanRes.ComposerList) > 0 {
		composerPhar, composerVer := findLatestComposerPhar(scanRes.ComposerList)
		if composerPhar != "" {
			res.ComposerReady = true
			res.ComposerVersion = composerVer
			if err := writeManaged("composer.cmd", renderComposerCmd(composerPhar)); err != nil {
				return nil, err
			}
			if err := writeManaged("composer", renderComposerSh(composerPhar)); err != nil {
				return nil, err
			}
		}
	}

	// 6. 清理不再需要的舊受管 Shim（保留非受管檔案）
	if err := cleanupManagedFiles(shimDir, expectedFiles); err != nil {
		return nil, err
	}

	generated := make([]string, 0, len(expectedFiles))
	for name := range expectedFiles {
		if strings.HasPrefix(name, ".") {
			continue
		}
		generated = append(generated, name)
	}
	sort.Strings(generated)
	res.GeneratedFiles = generated

	return res, nil
}

// findLatestComposerPhar 從掃描清單取出最新可用的 composer.phar
func findLatestComposerPhar(list []scanner.ServiceInfo) (string, string) {
	for _, item := range list {
		if strings.HasSuffix(strings.ToLower(item.ExePath), ".phar") {
			if _, err := os.Stat(item.ExePath); err == nil {
				return item.ExePath, item.Version
			}
		}
		// 相容舊資料夾結構：同目錄檢查 composer.phar
		candidate := filepath.Join(filepath.Dir(item.ExePath), "composer.phar")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, item.Version
		}
	}
	return "", ""
}

// renderBranchesTSV 產生供 Shim 與 wincmp-php 查詢的純 TAB 分隔索引表
// 欄位：MajorMin \t Version \t BranchAlias \t PHPDir \t PHPRCDir
func renderBranchesTSV(branches []PHPBranchInfo) string {
	var sb strings.Builder
	for _, b := range branches {
		sb.WriteString(b.MajorMin)
		sb.WriteByte('\t')
		sb.WriteString(b.Version)
		sb.WriteByte('\t')
		sb.WriteString(b.BranchAlias)
		sb.WriteByte('\t')
		sb.WriteString(b.PHPDir)
		sb.WriteByte('\t')
		sb.WriteString(b.PHPRCDir)
		sb.WriteString("\r\n")
	}
	return sb.String()
}

// escapeBatchValue 轉義 Windows batch set "..." 值中的百分號，避免被二次展開
func escapeBatchValue(s string) string {
	return strings.ReplaceAll(s, "%", "%%")
}

// escapePOSIXDoubleQuoted 轉義 POSIX sh 雙引號內的特殊字元
func escapePOSIXDoubleQuoted(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`")
	return r.Replace(s)
}

// toGitBashPath 將 Windows 路徑 (C:\foo\bar) 轉為 POSIX 風格 (C:/foo/bar，MSYS2/Git Bash 可直接執行並保留給 php.exe)
func toSlashPath(p string) string {
	return filepath.ToSlash(p)
}

// renderDirectPHPCmd 產生指向特定 PHP 分支的 .cmd Shim（例如 php82.cmd）
// 內含離線自癒兜底：平時直接復用 .runtime/php-x.y.z/php.ini（零開銷）；
// 若 .runtime 被手動清除且 WinCMP 未開啟，會自動從 conf/php/php.ini 補建一份可用設定。
func renderDirectPHPCmd(baseDir string, b PHPBranchInfo) string {
	winBase := escapeBatchValue(filepath.Clean(baseDir))
	phpDir := escapeBatchValue(b.PHPDir)
	phprcDir := escapeBatchValue(b.PHPRCDir)
	extSlash := escapeBatchValue(toSlashPath(filepath.Join(b.PHPDir, "ext")))
	cacertSlash := escapeBatchValue(toSlashPath(filepath.Join(baseDir, "conf", "ssl", "cacert.pem")))

	var sb strings.Builder
	sb.WriteString("@echo off\r\n")
	sb.WriteString(ManagedHeaderCmd + "\r\n")
	sb.WriteString("setlocal\r\n")
	sb.WriteString("set \"WINCMP_BASE=" + winBase + "\"\r\n")
	sb.WriteString("set \"PHP_DIR=" + phpDir + "\"\r\n")
	if phprcDir != "" {
		sb.WriteString("set \"PHPRC=" + phprcDir + "\"\r\n")
		sb.WriteString("if not exist \"%PHPRC%\\php.ini\" (\r\n")
		sb.WriteString("  if exist \"%WINCMP_BASE%\\conf\\php\\php.ini\" (\r\n")
		sb.WriteString("    if not exist \"%PHPRC%\" mkdir \"%PHPRC%\"\r\n")
		sb.WriteString("    copy /y \"%WINCMP_BASE%\\conf\\php\\php.ini\" \"%PHPRC%\\php.ini\" >nul\r\n")
		sb.WriteString("    >>\"%PHPRC%\\php.ini\" echo.\r\n")
		sb.WriteString("    >>\"%PHPRC%\\php.ini\" echo [PHP]\r\n")
		sb.WriteString("    >>\"%PHPRC%\\php.ini\" echo extension_dir = \"" + extSlash + "\"\r\n")
		sb.WriteString("    if exist \"%WINCMP_BASE%\\conf\\ssl\\cacert.pem\" (\r\n")
		sb.WriteString("      >>\"%PHPRC%\\php.ini\" echo openssl.cafile = \"" + cacertSlash + "\"\r\n")
		sb.WriteString("      >>\"%PHPRC%\\php.ini\" echo curl.cainfo = \"" + cacertSlash + "\"\r\n")
		sb.WriteString("    )\r\n")
		sb.WriteString("  )\r\n")
		sb.WriteString(")\r\n")
	}
	sb.WriteString("if exist \"%PHP_DIR%\\extras\\ssl\\openssl.cnf\" set \"OPENSSL_CONF=%PHP_DIR%\\extras\\ssl\\openssl.cnf\"\r\n")
	sb.WriteString("set \"PATH=%PHP_DIR%;%PATH%\"\r\n")
	sb.WriteString("\"%PHP_DIR%\\php.exe\" %*\r\n")
	sb.WriteString("exit /b %ERRORLEVEL%\r\n")
	return sb.String()
}

// renderDirectPHPSh 產生指向特定 PHP 分支的 POSIX Shell Shim（給 Git Bash 使用，含離線自癒兜底）
func renderDirectPHPSh(baseDir string, b PHPBranchInfo) string {
	winBase := escapePOSIXDoubleQuoted(toSlashPath(filepath.Clean(baseDir)))
	phpDir := escapePOSIXDoubleQuoted(toSlashPath(b.PHPDir))
	phprcDir := escapePOSIXDoubleQuoted(toSlashPath(b.PHPRCDir))
	var sb strings.Builder
	sb.WriteString("#!/usr/bin/env sh\n")
	sb.WriteString(ManagedHeaderSh + "\n")
	sb.WriteString("WINCMP_BASE=\"" + winBase + "\"\n")
	sb.WriteString("PHP_DIR=\"" + phpDir + "\"\n")
	if phprcDir != "" {
		sb.WriteString("export PHPRC=\"" + phprcDir + "\"\n")
		sb.WriteString("if [ ! -f \"$PHPRC/php.ini\" ] && [ -f \"$WINCMP_BASE/conf/php/php.ini\" ]; then\n")
		sb.WriteString("  mkdir -p \"$PHPRC\"\n")
		sb.WriteString("  cp -f \"$WINCMP_BASE/conf/php/php.ini\" \"$PHPRC/php.ini\"\n")
		sb.WriteString("  printf '\\n[PHP]\\nextension_dir = \"%s/ext\"\\n' \"$PHP_DIR\" >> \"$PHPRC/php.ini\"\n")
		sb.WriteString("  if [ -f \"$WINCMP_BASE/conf/ssl/cacert.pem\" ]; then\n")
		sb.WriteString("    printf 'openssl.cafile = \"%s/conf/ssl/cacert.pem\"\\ncurl.cainfo = \"%s/conf/ssl/cacert.pem\"\\n' \"$WINCMP_BASE\" \"$WINCMP_BASE\" >> \"$PHPRC/php.ini\"\n")
		sb.WriteString("  fi\n")
		sb.WriteString("fi\n")
	}
	sb.WriteString("if [ -f \"$PHP_DIR/extras/ssl/openssl.cnf\" ]; then\n")
	sb.WriteString("  export OPENSSL_CONF=\"$PHP_DIR/extras/ssl/openssl.cnf\"\n")
	sb.WriteString("fi\n")
	sb.WriteString("export PATH=\"$PHP_DIR:$PATH\"\n")
	sb.WriteString("exec \"$PHP_DIR/php.exe\" \"$@\"\n")
	return sb.String()
}

// renderDefaultPHPCmd 產生預設 php.cmd，動態讀取 WINCMP_PHP 或 .active_php 並查詢 .branches.tsv（含離線自癒）
func renderDefaultPHPCmd(baseDir string) string {
	winBase := escapeBatchValue(filepath.Clean(baseDir))
	cacertSlash := escapeBatchValue(toSlashPath(filepath.Join(baseDir, "conf", "ssl", "cacert.pem")))
	return strings.Join([]string{
		`@echo off`,
		ManagedHeaderCmd,
		`setlocal EnableDelayedExpansion`,
		`set "CLI_DIR=%~dp0"`,
		`set "TARGET=%WINCMP_PHP%"`,
		`if "!TARGET!"=="" (`,
		`  if exist "!CLI_DIR!.active_php" set /p TARGET=<"!CLI_DIR!.active_php"`,
		`)`,
		`set "TARGET=!TARGET: =!"`,
		`if /i "!TARGET:~0,3!"=="php" set "TARGET=!TARGET:~3!"`,
		`if "!TARGET:~1,1!" NEQ "." if "!TARGET:~2,1!"=="" if "!TARGET:~1,1!" NEQ "" (`,
		`  set "TARGET=!TARGET:~0,1!.!TARGET:~1,1!"`,
		`)`,
		`set "PHP_DIR="`,
		`set "PHPRC_DIR="`,
		`if exist "!CLI_DIR!.branches.tsv" (`,
		`  for /f "usebackq tokens=1-5 delims=	" %%A in ("!CLI_DIR!.branches.tsv") do (`,
		`    if /i "%%A"=="!TARGET!" (`,
		`      set "PHP_DIR=%%D"`,
		`      set "PHPRC_DIR=%%E"`,
		`    )`,
		`  )`,
		`)`,
		`if "!PHP_DIR!"=="" (`,
		`  echo [WinCMP CLI] PHP branch "!TARGET!" not found. Run "wincmp-php list" to inspect available versions.>&2`,
		`  exit /b 1`,
		`)`,
		`if "!PHPRC_DIR!"=="" set "PHPRC_DIR=-"`,
		`for /f "delims=" %%P in ("!PHP_DIR!") do for /f "delims=" %%R in ("!PHPRC_DIR!") do (`,
		`  endlocal`,
		`  setlocal`,
		`  set "WINCMP_BASE=` + winBase + `"`,
		`  set "WINCMP_RUN_DIR=%%P"`,
		`  set "WINCMP_RUN_PHPRC=%%R"`,
		`  goto :exec_php`,
		`)`,
		`:exec_php`,
		`if not "%WINCMP_RUN_PHPRC%"=="-" (`,
		`  set "PHPRC=%WINCMP_RUN_PHPRC%"`,
		`  if not exist "%WINCMP_RUN_PHPRC%\php.ini" (`,
		`    if exist "%WINCMP_BASE%\conf\php\php.ini" (`,
		`      if not exist "%WINCMP_RUN_PHPRC%" mkdir "%WINCMP_RUN_PHPRC%"`,
		`      copy /y "%WINCMP_BASE%\conf\php\php.ini" "%WINCMP_RUN_PHPRC%\php.ini" >nul`,
		`      >>"%WINCMP_RUN_PHPRC%\php.ini" echo.`,
		`      >>"%WINCMP_RUN_PHPRC%\php.ini" echo [PHP]`,
		`      >>"%WINCMP_RUN_PHPRC%\php.ini" echo extension_dir = "%WINCMP_RUN_DIR:\=/%/ext"`,
		`      if exist "%WINCMP_BASE%\conf\ssl\cacert.pem" (`,
		`        >>"%WINCMP_RUN_PHPRC%\php.ini" echo openssl.cafile = "` + cacertSlash + `"`,
		`        >>"%WINCMP_RUN_PHPRC%\php.ini" echo curl.cainfo = "` + cacertSlash + `"`,
		`      )`,
		`    )`,
		`  )`,
		`)`,
		`if exist "%WINCMP_RUN_DIR%\extras\ssl\openssl.cnf" set "OPENSSL_CONF=%WINCMP_RUN_DIR%\extras\ssl\openssl.cnf"`,
		`set "PATH=%WINCMP_RUN_DIR%;%PATH%"`,
		`"%WINCMP_RUN_DIR%\php.exe" %*`,
		`exit /b %ERRORLEVEL%`,
		``,
	}, "\r\n")
}

// renderDefaultPHPSh 產生預設 php POSIX Shell Shim（支援 Git Bash、WINCMP_PHP 覆蓋與離線自癒）
func renderDefaultPHPSh(baseDir string) string {
	winBase := escapePOSIXDoubleQuoted(toSlashPath(filepath.Clean(baseDir)))
	return strings.Join([]string{
		`#!/usr/bin/env sh`,
		ManagedHeaderSh,
		`WINCMP_BASE="` + winBase + `"`,
		`CLI_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"`,
		`TARGET="${WINCMP_PHP:-}"`,
		`if [ -z "$TARGET" ] && [ -f "$CLI_DIR/.active_php" ]; then`,
		`  TARGET="$(tr -d '\r\n ' < "$CLI_DIR/.active_php")"`,
		`fi`,
		`TARGET="$(printf '%s' "$TARGET" | sed 's/^[Pp][Hh][Pp]//')"`,
		`case "$TARGET" in`,
		`  [0-9][0-9]) TARGET="$(printf '%s' "$TARGET" | sed 's/^\([0-9]\)\([0-9]\)$/\1.\2/')" ;;`,
		`esac`,
		`PHP_DIR=""`,
		`PHPRC_DIR=""`,
		`if [ -f "$CLI_DIR/.branches.tsv" ]; then`,
		`  while IFS="$(printf '\t')" read -r branch ver alias dir phprc; do`,
		`    dir="$(printf '%s' "$dir" | tr -d '\r')"`,
		`    phprc="$(printf '%s' "$phprc" | tr -d '\r')"`,
		`    if [ "$branch" = "$TARGET" ]; then`,
		`      PHP_DIR="$dir"`,
		`      PHPRC_DIR="$phprc"`,
		`      break`,
		`    fi`,
		`  done < "$CLI_DIR/.branches.tsv"`,
		`fi`,
		`if [ -z "$PHP_DIR" ]; then`,
		`  printf '[WinCMP CLI] PHP branch "%s" not found. Run "wincmp-php list" to inspect available versions.\n' "$TARGET" >&2`,
		`  exit 1`,
		`fi`,
		`PHP_DIR_POSIX="$(printf '%s' "$PHP_DIR" | tr '\\' '/')"`,
		`if [ -n "$PHPRC_DIR" ]; then`,
		`  export PHPRC="$(printf '%s' "$PHPRC_DIR" | tr '\\' '/')"`,
		`  if [ ! -f "$PHPRC/php.ini" ] && [ -f "$WINCMP_BASE/conf/php/php.ini" ]; then`,
		`    mkdir -p "$PHPRC"`,
		`    cp -f "$WINCMP_BASE/conf/php/php.ini" "$PHPRC/php.ini"`,
		`    printf '\n[PHP]\nextension_dir = "%s/ext"\n' "$PHP_DIR_POSIX" >> "$PHPRC/php.ini"`,
		`    if [ -f "$WINCMP_BASE/conf/ssl/cacert.pem" ]; then`,
		`      printf 'openssl.cafile = "%s/conf/ssl/cacert.pem"\ncurl.cainfo = "%s/conf/ssl/cacert.pem"\n' "$WINCMP_BASE" "$WINCMP_BASE" >> "$PHPRC/php.ini"`,
		`    fi`,
		`  fi`,
		`fi`,
		`if [ -f "$PHP_DIR_POSIX/extras/ssl/openssl.cnf" ]; then`,
		`  export OPENSSL_CONF="$PHP_DIR_POSIX/extras/ssl/openssl.cnf"`,
		`fi`,
		`export PATH="$PHP_DIR_POSIX:$PATH"`,
		`exec "$PHP_DIR_POSIX/php.exe" "$@"`,
		``,
	}, "\n")
}

// renderComposerCmd 產生透過當前 WinCMP 預設 php 執行的 composer.cmd
func renderComposerCmd(composerPhar string) string {
	phar := escapeBatchValue(composerPhar)
	return strings.Join([]string{
		`@echo off`,
		ManagedHeaderCmd,
		`call "%~dp0php.cmd" "` + phar + `" %*`,
		`exit /b %ERRORLEVEL%`,
		``,
	}, "\r\n")
}

// renderComposerSh 產生 Git Bash 版 composer shim
func renderComposerSh(composerPhar string) string {
	phar := escapePOSIXDoubleQuoted(toSlashPath(composerPhar))
	return strings.Join([]string{
		`#!/usr/bin/env sh`,
		ManagedHeaderSh,
		`CLI_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"`,
		`exec "$CLI_DIR/php" "` + phar + `" "$@"`,
		``,
	}, "\n")
}

// renderWincmpPHPCmd 產生本機終端快速切換指令 wincmp-php.cmd
// 支援: wincmp-php list | wincmp-php current | wincmp-php use <8.5|85|php85>
func renderWincmpPHPCmd() string {
	return strings.Join([]string{
		`@echo off`,
		ManagedHeaderCmd,
		`setlocal EnableDelayedExpansion`,
		`set "CLI_DIR=%~dp0"`,
		`set "CMD=%~1"`,
		`if "!CMD!"=="" set "CMD=current"`,
		`if /i "!CMD!"=="list" goto :do_list`,
		`if /i "!CMD!"=="ls" goto :do_list`,
		`if /i "!CMD!"=="current" goto :do_current`,
		`if /i "!CMD!"=="use" goto :do_use`,
		`goto :do_help`,
		``,
		`:do_list`,
		`set "ACTIVE="`,
		`if exist "!CLI_DIR!.active_php" set /p ACTIVE=<"!CLI_DIR!.active_php"`,
		`set "ACTIVE=!ACTIVE: =!"`,
		`echo WinCMP PHP CLI Versions:`,
		`if not exist "!CLI_DIR!.branches.tsv" (`,
		`  echo   [no PHP versions detected]`,
		`  exit /b 1`,
		`)`,
		`for /f "usebackq tokens=1-5 delims=	" %%A in ("!CLI_DIR!.branches.tsv") do (`,
		`  if /i "%%A"=="!ACTIVE!" (`,
		`    echo   * %%A  - %%B  [alias: %%C]  [default]`,
		`  ) else (`,
		`    echo     %%A  - %%B  [alias: %%C]`,
		`  )`,
		`)`,
		`if not "!WINCMP_PHP!"=="" echo.`,
		`if not "!WINCMP_PHP!"=="" echo   Session override active: WINCMP_PHP=!WINCMP_PHP!`,
		`exit /b 0`,
		``,
		`:do_current`,
		`set "ACTIVE="`,
		`if exist "!CLI_DIR!.active_php" set /p ACTIVE=<"!CLI_DIR!.active_php"`,
		`set "ACTIVE=!ACTIVE: =!"`,
		`set "EFFECTIVE=!ACTIVE!"`,
		`set "SRC=default"`,
		`if not "!WINCMP_PHP!"=="" (`,
		`  set "EFFECTIVE=!WINCMP_PHP!"`,
		`  set "SRC=WINCMP_PHP env"`,
		`)`,
		`set "FOUND_VER="`,
		`set "FOUND_DIR="`,
		`if exist "!CLI_DIR!.branches.tsv" (`,
		`  for /f "usebackq tokens=1-5 delims=	" %%A in ("!CLI_DIR!.branches.tsv") do (`,
		`    if /i "%%A"=="!EFFECTIVE!" (`,
		`      set "FOUND_VER=%%B"`,
		`      set "FOUND_DIR=%%D"`,
		`    )`,
		`  )`,
		`)`,
		`if "!FOUND_VER!"=="" (`,
		`  echo Current PHP CLI: !EFFECTIVE! [not installed]`,
		`  exit /b 1`,
		`)`,
		`echo Current PHP CLI: !EFFECTIVE! - !FOUND_VER! [!SRC!]`,
		`echo Path: !FOUND_DIR!\php.exe`,
		`exit /b 0`,
		``,
		`:do_use`,
		`set "REQ=%~2"`,
		`if "!REQ!"=="" (`,
		`  echo Usage: wincmp-php use ^<version^>  e.g. wincmp-php use 8.5`,
		`  exit /b 1`,
		`)`,
		`set "REQ=!REQ: =!"`,
		`if /i "!REQ:~0,3!"=="php" set "REQ=!REQ:~3!"`,
		`if "!REQ:~1,1!" NEQ "." if "!REQ:~2,1!"=="" if "!REQ:~1,1!" NEQ "" (`,
		`  set "REQ=!REQ:~0,1!.!REQ:~1,1!"`,
		`)`,
		`set "MATCH_VER="`,
		`if exist "!CLI_DIR!.branches.tsv" (`,
		`  for /f "usebackq tokens=1-5 delims=	" %%A in ("!CLI_DIR!.branches.tsv") do (`,
		`    if /i "%%A"=="!REQ!" set "MATCH_VER=%%B"`,
		`  )`,
		`)`,
		`if "!MATCH_VER!"=="" (`,
		`  echo [WinCMP CLI] PHP branch "!REQ!" is not installed in WinCMP.>&2`,
		`  echo Run "wincmp-php list" to view installed versions.>&2`,
		`  exit /b 1`,
		`)`,
		`> "!CLI_DIR!.active_php" echo !REQ!`,
		`echo Switched default WinCMP PHP CLI to !REQ! - !MATCH_VER!.`,
		`if not "!WINCMP_PHP!"=="" echo Note: WINCMP_PHP=!WINCMP_PHP! is overriding this terminal session.`,
		`exit /b 0`,
		``,
		`:do_help`,
		`echo WinCMP PHP CLI Switcher`,
		`echo Usage:`,
		`echo   wincmp-php list          List installed PHP versions and aliases`,
		`echo   wincmp-php current       Show active PHP CLI version`,
		`echo   wincmp-php use ^<ver^>     Switch default PHP version, e.g. 8.2, 8.5, 85`,
		`exit /b 0`,
		``,
	}, "\r\n")
}

// renderWincmpPHPSh 產生 Git Bash 版 wincmp-php 切換腳本
func renderWincmpPHPSh() string {
	return strings.Join([]string{
		`#!/usr/bin/env sh`,
		ManagedHeaderSh,
		`CLI_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"`,
		`CMD="${1:-current}"`,
		`normalize_ver() {`,
		`  v="$(printf '%s' "$1" | tr -d ' \r\n' | sed 's/^[Pp][Hh][Pp]//')"`,
		`  case "$v" in`,
		`    [0-9][0-9]) printf '%s' "$v" | sed 's/^\([0-9]\)\([0-9]\)$/\1.\2/' ;;`,
		`    *) printf '%s' "$v" ;;`,
		`  esac`,
		`}`,
		`read_active() {`,
		`  if [ -f "$CLI_DIR/.active_php" ]; then`,
		`    tr -d '\r\n ' < "$CLI_DIR/.active_php"`,
		`  fi`,
		`}`,
		`case "$CMD" in`,
		`  list|ls)`,
		`    ACTIVE="$(read_active)"`,
		`    printf 'WinCMP PHP CLI Versions:\n'`,
		`    if [ ! -f "$CLI_DIR/.branches.tsv" ]; then`,
		`      printf '  (no PHP versions detected)\n'`,
		`      exit 1`,
		`    fi`,
		`    while IFS="$(printf '\t')" read -r branch ver alias dir phprc; do`,
		`      if [ "$branch" = "$ACTIVE" ]; then`,
		`        printf '  * %s  (%s)  [alias: %s]  [default]\n' "$branch" "$ver" "$alias"`,
		`      else`,
		`        printf '    %s  (%s)  [alias: %s]\n' "$branch" "$ver" "$alias"`,
		`      fi`,
		`    done < "$CLI_DIR/.branches.tsv"`,
		`    if [ -n "${WINCMP_PHP:-}" ]; then`,
		`      printf '\n  Session override active: WINCMP_PHP=%s\n' "$WINCMP_PHP"`,
		`    fi`,
		`    ;;`,
		`  current)`,
		`    ACTIVE="$(read_active)"`,
		`    EFFECTIVE="$ACTIVE"`,
		`    SRC="default"`,
		`    if [ -n "${WINCMP_PHP:-}" ]; then`,
		`      EFFECTIVE="$(normalize_ver "$WINCMP_PHP")"`,
		`      SRC="WINCMP_PHP env"`,
		`    fi`,
		`    FOUND_VER=""`,
		`    FOUND_DIR=""`,
		`    if [ -f "$CLI_DIR/.branches.tsv" ]; then`,
		`      while IFS="$(printf '\t')" read -r branch ver alias dir phprc; do`,
		`        dir="$(printf '%s' "$dir" | tr -d '\r')"`,
		`        if [ "$branch" = "$EFFECTIVE" ]; then`,
		`          FOUND_VER="$ver"`,
		`          FOUND_DIR="$dir"`,
		`          break`,
		`        fi`,
		`      done < "$CLI_DIR/.branches.tsv"`,
		`    fi`,
		`    if [ -z "$FOUND_VER" ]; then`,
		`      printf 'Current PHP CLI: %s (not installed)\n' "$EFFECTIVE"`,
		`      exit 1`,
		`    fi`,
		`    printf 'Current PHP CLI: %s (%s) [%s]\n' "$EFFECTIVE" "$FOUND_VER" "$SRC"`,
		`    printf 'Path: %s/php.exe\n' "$(printf '%s' "$FOUND_DIR" | tr '\\' '/')"`,
		`    ;;`,
		`  use)`,
		`    REQ="$(normalize_ver "${2:-}")"`,
		`    if [ -z "$REQ" ]; then`,
		`      printf 'Usage: wincmp-php use <version>  (e.g. wincmp-php use 8.5)\n'`,
		`      exit 1`,
		`    fi`,
		`    MATCH_VER=""`,
		`    if [ -f "$CLI_DIR/.branches.tsv" ]; then`,
		`      while IFS="$(printf '\t')" read -r branch ver alias dir phprc; do`,
		`        if [ "$branch" = "$REQ" ]; then`,
		`          MATCH_VER="$ver"`,
		`          break`,
		`        fi`,
		`      done < "$CLI_DIR/.branches.tsv"`,
		`    fi`,
		`    if [ -z "$MATCH_VER" ]; then`,
		`      printf '[WinCMP CLI] PHP branch "%s" is not installed in WinCMP.\n' "$REQ" >&2`,
		`      printf 'Run "wincmp-php list" to view installed versions.\n' >&2`,
		`      exit 1`,
		`    fi`,
		`    printf '%s\n' "$REQ" > "$CLI_DIR/.active_php"`,
		`    printf 'Switched default WinCMP PHP CLI to %s (%s).\n' "$REQ" "$MATCH_VER"`,
		`    if [ -n "${WINCMP_PHP:-}" ]; then`,
		`      printf 'Note: WINCMP_PHP=%s is overriding this terminal session.\n' "$WINCMP_PHP"`,
		`    fi`,
		`    ;;`,
		`  *)`,
		`    printf 'WinCMP PHP CLI Switcher\n'`,
		`    printf 'Usage:\n'`,
		`    printf '  wincmp-php list          List installed PHP versions and aliases\n'`,
		`    printf '  wincmp-php current       Show active PHP CLI version\n'`,
		`    printf '  wincmp-php use <ver>     Switch default PHP version (e.g. 8.2, 8.5, 85)\n'`,
		`    ;;`,
		`esac`,
		``,
	}, "\n")
}

// cleanupManagedFiles 刪除 shimDir 中不在 expectedFiles 內的 WinCMP 受管檔案
func cleanupManagedFiles(shimDir string, expectedFiles map[string]bool) error {
	entries, err := os.ReadDir(shimDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("無法讀取 CLI Shim 目錄 %s: %w", shimDir, err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		if expectedFiles[lower] {
			continue
		}

		fullPath := filepath.Join(shimDir, name)
		// 內部狀態檔只在預期集合為空（停用或無任何 PHP）時清理
		if lower == activePHPFileName || lower == branchesFileName {
			_ = os.Remove(fullPath)
			continue
		}

		if isWinCMPManagedFile(fullPath) {
			_ = os.Remove(fullPath)
		}
	}
	return nil
}

// isWinCMPManagedFile 檢查檔案開頭是否帶有 WinCMP Managed Header，避免誤刪使用者自建檔案
func isWinCMPManagedFile(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	head := string(data)
	if len(head) > 512 {
		head = head[:512]
	}
	return strings.Contains(head, ManagedHeaderCmd) || strings.Contains(head, ManagedHeaderSh)
}

// isTransientFileLockError 判斷是否為 Windows 暫時性檔案佔用或權限拒絕錯誤
// (ERROR_ACCESS_DENIED=5, ERROR_SHARING_VIOLATION=32, ERROR_LOCK_VIOLATION=33)
func isTransientFileLockError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrPermission) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == 5 || errno == 32 || errno == 33
	}
	return false
}

// atomicWriteFile 以暫存檔 + Rename 原子寫入，避免寫入中斷留下半截檔案；
// 若遇到 Windows 暫時性檔案佔用（如 IDE 存檔或防毒掃描），自動進行短暫退避重試並回傳友善提示。
func atomicWriteFile(targetPath string, content []byte, perm os.FileMode) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("%s (%s): %w", i18n.T("無法建立設定檔目錄"), dir, err)
	}

	tmp, err := os.CreateTemp(dir, filepath.Base(targetPath)+".tmp-*")
	if err != nil {
		if isTransientFileLockError(err) {
			return fmt.Errorf("%s (%s): %w", i18n.T("目錄無法寫入，請確認權限或防毒軟體設定"), dir, err)
		}
		return fmt.Errorf("%s (%s): %w", i18n.T("無法建立暫存檔"), dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("%s: %w", i18n.T("寫入暫存檔失敗"), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("關閉暫存檔失敗"), err)
	}
	_ = os.Chmod(tmpPath, perm)

	backoffs := []time.Duration{80 * time.Millisecond, 160 * time.Millisecond, 320 * time.Millisecond}
	var renameErr error
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		renameErr = os.Rename(tmpPath, targetPath)
		if renameErr == nil {
			cleanup = false
			return nil
		}
		if !isTransientFileLockError(renameErr) || attempt == len(backoffs) {
			break
		}
		time.Sleep(backoffs[attempt])
	}

	if isTransientFileLockError(renameErr) {
		return fmt.Errorf("%s (%s): %w", i18n.T("目標檔案正被其他程式佔用或設為唯讀，請先關閉相關程式或解除唯讀後重試"), targetPath, renameErr)
	}
	return fmt.Errorf("%s (%s): %w", i18n.T("寫入目標檔案失敗"), targetPath, renameErr)
}
