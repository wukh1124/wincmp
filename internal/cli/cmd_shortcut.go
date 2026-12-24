package cli

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf16"

	"wincmp/internal/i18n"
)

// cmdShortcutManagedArgsRegex 嚴格比對由 WinCMP 產生的 CMD 捷徑受管參數
var cmdShortcutManagedArgsRegex = regexp.MustCompile(`(?i)^\s*/k\s+if\s+exist\s+"([^"]+)"\s+set\s+"PATH=([^;"]+);%PATH%"\s*$`)

// detectStartMenuCMDShortcutPath 偵測當前使用者開始選單中的「命令提示字元」捷徑 (Command Prompt.lnk)
func detectStartMenuCMDShortcutPath() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return ""
	}
	candidate := filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "System Tools", "Command Prompt.lnk")
	if fileExists(candidate) {
		return filepath.Clean(candidate)
	}
	return ""
}

// renderCMDShortcutArguments 產生安全且具容錯能力的 CMD 捷徑啟動參數
// 當 WinCMP 被移除或搬移時，if exist 會自動略過，不影響原有 CMD 正常開啟
func renderCMDShortcutArguments(cliDir string) (string, error) {
	cleanDir := filepath.Clean(strings.TrimSpace(cliDir))
	if cleanDir == "" || cleanDir == "." {
		return "", fmt.Errorf("%s", i18n.T("CLI 目錄路徑無效"))
	}
	if strings.ContainsAny(cleanDir, "\"\r\n&|<>^%") {
		return "", fmt.Errorf("%s", i18n.T("WinCMP CLI 路徑包含不支援的特殊字元，無法寫入 CMD 啟動命令列"))
	}
	return fmt.Sprintf(`/k if exist "%s" set "PATH=%s;%%PATH%%"`, cleanDir, cleanDir), nil
}

// extractWinCMPDirFromCMDArgs 判斷捷徑參數是否為 WinCMP 受管格式，並擷取其中記錄的 CLI 路徑
func extractWinCMPDirFromCMDArgs(args string) (string, bool) {
	m := cmdShortcutManagedArgsRegex.FindStringSubmatch(args)
	if len(m) < 3 {
		return "", false
	}
	p1 := strings.TrimRight(filepath.Clean(strings.TrimSpace(m[1])), `\/`)
	p2 := strings.TrimRight(filepath.Clean(strings.TrimSpace(m[2])), `\/`)
	if p1 == "" || !strings.EqualFold(p1, p2) {
		return "", false
	}
	return m[1], true
}

// parseLnkArguments 依微軟 [MS-SHLLINK] 二進位規格純 Go 唯讀解析 .lnk 檔案的 COMMAND_LINE_ARGUMENTS，
// 避免在 ListIntegrations 掃描期間啟動外部行程。
func parseLnkArguments(data []byte) (string, error) {
	const (
		headerSize        = 0x4C
		hasTargetIDList   = 1 << 0
		hasLinkInfo       = 1 << 1
		hasName           = 1 << 2
		hasRelativePath   = 1 << 3
		hasWorkingDir     = 1 << 4
		hasArguments      = 1 << 5
		isUnicode         = 1 << 7
	)
	if len(data) < headerSize {
		return "", fmt.Errorf("無效的 .lnk 檔案長度")
	}
	if binary.LittleEndian.Uint32(data[0:4]) != headerSize {
		return "", fmt.Errorf("無效的 .lnk HeaderSize")
	}
	// 驗證標準 ShellLink CLSID: 00021401-0000-0000-C000-000000000046
	expectedCLSID := [16]byte{0x01, 0x14, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}
	for i := 0; i < 16; i++ {
		if data[4+i] != expectedCLSID[i] {
			return "", fmt.Errorf("無效的 .lnk CLSID")
		}
	}

	flags := binary.LittleEndian.Uint32(data[20:24])
	if flags&hasArguments == 0 {
		return "", nil
	}

	pos := headerSize
	if flags&hasTargetIDList != 0 {
		if pos+2 > len(data) {
			return "", fmt.Errorf(".lnk LinkTargetIDList 截斷")
		}
		idListSize := int(binary.LittleEndian.Uint16(data[pos : pos+2]))
		pos += 2 + idListSize
		if pos > len(data) {
			return "", fmt.Errorf(".lnk LinkTargetIDList 超出檔案範圍")
		}
	}

	if flags&hasLinkInfo != 0 {
		if pos+4 > len(data) {
			return "", fmt.Errorf(".lnk LinkInfo 截斷")
		}
		linkInfoSize := int(binary.LittleEndian.Uint32(data[pos : pos+4]))
		if linkInfoSize < 4 || pos+linkInfoSize > len(data) {
			return "", fmt.Errorf(".lnk LinkInfo 大小異常")
		}
		pos += linkInfoSize
	}

	unicode := flags&isUnicode != 0
	readStringData := func() (string, error) {
		if pos+2 > len(data) {
			return "", fmt.Errorf(".lnk StringData 長度截斷")
		}
		count := int(binary.LittleEndian.Uint16(data[pos : pos+2]))
		pos += 2
		if unicode {
			byteLen := count * 2
			if pos+byteLen > len(data) {
				return "", fmt.Errorf(".lnk Unicode StringData 截斷")
			}
			u16 := make([]uint16, count)
			for i := 0; i < count; i++ {
				u16[i] = binary.LittleEndian.Uint16(data[pos+i*2 : pos+i*2+2])
			}
			pos += byteLen
			return string(utf16.Decode(u16)), nil
		}
		if pos+count > len(data) {
			return "", fmt.Errorf(".lnk ANSI StringData 截斷")
		}
		s := string(data[pos : pos+count])
		pos += count
		return s, nil
	}

	for _, bit := range []uint32{hasName, hasRelativePath, hasWorkingDir} {
		if flags&bit != 0 {
			if _, err := readStringData(); err != nil {
				return "", err
			}
		}
	}
	return readStringData()
}

// InspectCMDShortcut 唯讀檢查 .lnk 捷徑對 WinCMP CLI 的整合狀態
func InspectCMDShortcut(lnkPath string, cliDir string) (IntegrationStatus, string) {
	data, err := os.ReadFile(lnkPath)
	if err != nil {
		return StatusNotIntegrated, ""
	}
	args, err := parseLnkArguments(data)
	if err != nil {
		return StatusNotIntegrated, ""
	}
	recorded, ok := extractWinCMPDirFromCMDArgs(args)
	if !ok {
		return StatusNotIntegrated, ""
	}
	target := strings.TrimRight(filepath.Clean(strings.TrimSpace(cliDir)), `\/`)
	cleanedRec := strings.TrimRight(filepath.Clean(strings.TrimSpace(recorded)), `\/`)
	if strings.EqualFold(cleanedRec, target) {
		return StatusIntegrated, recorded
	}
	return StatusOutdated, recorded
}

// setLnkArgumentsViaCOM 透過 Windows 內建 PowerShell + WScript.Shell COM 物件安全更新 .lnk 的 Arguments，
// 完整保留原捷徑的 TargetPath、IconLocation、WorkingDirectory 與快速鍵。
// 所有路徑與參數皆透過環境變數傳遞，嚴禁字串拼接防範命令注入。
func setLnkArgumentsViaCOM(lnkPath string, newArgs string) error {
	const psScript = `$ErrorActionPreference = 'Stop'
$shell = New-Object -ComObject WScript.Shell
$sc = $shell.CreateShortcut($env:WINCMP_LNK_PATH)
if ([string]::IsNullOrWhiteSpace($sc.TargetPath) -or -not ($sc.TargetPath.ToLowerInvariant().EndsWith('cmd.exe'))) {
    throw 'Shortcut target is not cmd.exe'
}
$sc.Arguments = $env:WINCMP_LNK_ARGS
$sc.Save()`

	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	cmd.Env = append(os.Environ(),
		"WINCMP_LNK_PATH="+filepath.Clean(lnkPath),
		"WINCMP_LNK_ARGS="+newArgs,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%w (%s)", err, msg)
		}
		return err
	}
	return nil
}

// applyStartMenuCMDShortcut 安全套用或移除開始選單 Command Prompt.lnk 的 WinCMP 啟動參數
func applyStartMenuCMDShortcut(lnkPath string, cliDir string, remove bool) error {
	data, err := os.ReadFile(lnkPath)
	if err != nil {
		if os.IsNotExist(err) && remove {
			return nil
		}
		return fmt.Errorf("%s: %w", i18n.T("讀取開始選單 CMD 捷徑失敗"), err)
	}

	currentArgs, err := parseLnkArguments(data)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("解析開始選單 CMD 捷徑失敗"), err)
	}

	if remove {
		if _, managed := extractWinCMPDirFromCMDArgs(currentArgs); !managed {
			return nil
		}
		if err := setLnkArgumentsViaCOM(lnkPath, ""); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("還原開始選單 CMD 捷徑失敗"), err)
		}
		return nil
	}

	desiredArgs, err := renderCMDShortcutArguments(cliDir)
	if err != nil {
		return err
	}
	if strings.TrimSpace(currentArgs) == desiredArgs {
		return nil
	}

	// 安全防護：若使用者原本就設有自訂啟動參數，拒絕覆蓋以免破壞原設定
	if strings.TrimSpace(currentArgs) != "" {
		if _, managed := extractWinCMPDirFromCMDArgs(currentArgs); !managed {
			return fmt.Errorf("%s", i18n.T("偵測到開始選單 CMD 捷徑已有自訂啟動參數，為避免覆蓋原設定，請手動調整"))
		}
	}

	// 僅在尚無原始備份時建立 .wincmp.bak，確保永遠保留使用者最初的原始捷徑
	bakPath := lnkPath + ".wincmp.bak"
	if !fileExists(bakPath) {
		_ = os.WriteFile(bakPath, data, 0644)
	}

	if err := setLnkArgumentsViaCOM(lnkPath, desiredArgs); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("更新開始選單 CMD 捷徑失敗"), err)
	}
	return nil
}
