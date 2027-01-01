package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"

	"wincmp/internal/i18n"
)

// IntegrationStatus 表示外部工具對 WinCMP bin/cli 的整合狀態
type IntegrationStatus string

const (
	StatusIntegrated    IntegrationStatus = "integrated"     // 已整合且路徑一致
	StatusOutdated      IntegrationStatus = "outdated"       // 已整合但指向舊路徑（例如搬移 WinCMP 目錄）
	StatusNotIntegrated IntegrationStatus = "not_integrated" // 已偵測到工具但尚未整合
	StatusNotFound      IntegrationStatus = "not_found"      // 系統未安裝該工具
)

const (
	psBlockStart   = "# >>> WinCMP CLI managed block >>>"
	psBlockEnd     = "# <<< WinCMP CLI managed block <<<"
	bashBlockStart = "# >>> WinCMP CLI managed block >>>"
	bashBlockEnd   = "# <<< WinCMP CLI managed block <<<"
)

// IntegrationItem 描述一個可一鍵整合的 IDE、Shell 或使用者環境變數目標
type IntegrationItem struct {
	ID          string            `json:"id"`           // 唯一識別碼，如 "ide:antigravity", "shell:powershell5", "env:user-path"
	Name        string            `json:"name"`         // 顯示名稱
	Category    string            `json:"category"`     // "ide" | "shell" | "env"
	TargetPath  string            `json:"target_path"`  // 目標設定檔路徑或 Registry 說明
	Status      IntegrationStatus `json:"status"`       // 整合狀態
	CurrentPath string            `json:"current_path"` // 目前設定檔中指向的 WinCMP CLI 路徑（若有）
	IsCustom    bool              `json:"is_custom"`    // 是否為使用者手動新增的自訂 IDE settings.json
	Note        string            `json:"note"`         // 補充說明（例如優先序限制提醒）
}

// EnvDiagnosis 提供本機 php 指令與 PATH 衝突診斷資訊
type EnvDiagnosis struct {
	ShimDir              string   `json:"shim_dir"`
	DetectedPHPPaths     []string `json:"detected_php_paths"`      // 目前環境中透過 where php 找到的所有 php 路徑
	ActiveWherePHP       string   `json:"active_where_php"`        // 第一順位命中的 php 路徑
	ActiveIsWinCMP       bool     `json:"active_is_wincmp"`        // 第一順位是否已為本 WinCMP 的 bin/cli
	HasSystemPHPConflict bool     `json:"has_system_php_conflict"` // System (Machine) PATH 是否存在外部 PHP（會搶先於 User PATH）
	SystemPHPPaths       []string `json:"system_php_paths"`        // Machine PATH 中找到的外部 PHP 路徑清單
}

// ideSpec 定義支援自動偵測的 VS Code 系 IDE
type ideSpec struct {
	ID         string
	Name       string
	AppDataDir string // 相對於 %APPDATA% 的資料夾名稱
}

var knownVSCodeIDEs = []ideSpec{
	{ID: "ide:antigravity", Name: "Antigravity", AppDataDir: "Antigravity"},
	{ID: "ide:vscode", Name: "VS Code", AppDataDir: "Code"},
	{ID: "ide:vscode-insiders", Name: "VS Code Insiders", AppDataDir: "Code - Insiders"},
	{ID: "ide:cursor", Name: "Cursor", AppDataDir: "Cursor"},
	{ID: "ide:windsurf", Name: "Windsurf", AppDataDir: "Windsurf"},
}

// ListIntegrations 掃描所有支援的 IDE、Shell Profile 與使用者 PATH，回傳目前整合狀態清單
func ListIntegrations(baseDir string, customIDESettings []string) []IntegrationItem {
	cliDir := ShimDir(baseDir)
	items := make([]IntegrationItem, 0, len(knownVSCodeIDEs)+len(customIDESettings)+4)

	appData := os.Getenv("APPDATA")
	seenSettingsPaths := make(map[string]bool)

	// 1. 自動偵測常見 VS Code 系 IDE
	for _, spec := range knownVSCodeIDEs {
		if appData == "" {
			continue
		}
		ideRoot := filepath.Join(appData, spec.AppDataDir)
		settingsPath := filepath.Join(ideRoot, "User", "settings.json")
		seenSettingsPaths[strings.ToLower(filepath.Clean(settingsPath))] = true

		item := IntegrationItem{
			ID:         spec.ID,
			Name:       spec.Name,
			Category:   "ide",
			TargetPath: settingsPath,
			Status:     StatusNotFound,
		}

		if info, err := os.Stat(ideRoot); err == nil && info.IsDir() {
			status, matched := inspectSettingsFile(settingsPath, cliDir)
			item.Status = status
			item.CurrentPath = matched
		}
		items = append(items, item)
	}

	// 2. 使用者手動新增的自訂 IDE settings.json
	for _, rawPath := range customIDESettings {
		cleaned := filepath.Clean(strings.TrimSpace(rawPath))
		if cleaned == "" || cleaned == "." {
			continue
		}
		lower := strings.ToLower(cleaned)
		if seenSettingsPaths[lower] {
			continue
		}
		seenSettingsPaths[lower] = true

		status, matched := inspectSettingsFile(cleaned, cliDir)
		label := inferCustomIDEName(cleaned)
		items = append(items, IntegrationItem{
			ID:          "ide:custom:" + cleaned,
			Name:        label,
			Category:    "ide",
			TargetPath:  cleaned,
			Status:      status,
			CurrentPath: matched,
			IsCustom:    true,
		})
	}

	// 3. PowerShell 5.1 Profile
	docsDir := resolveDocumentsDir()
	if docsDir != "" {
		ps5Profile := filepath.Join(docsDir, "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1")
		ps5Status, ps5Matched := inspectManagedBlockFile(ps5Profile, psBlockStart, psBlockEnd, cliDir, false)
		items = append(items, IntegrationItem{
			ID:          "shell:powershell5",
			Name:        "Windows PowerShell 5.1",
			Category:    "shell",
			TargetPath:  ps5Profile,
			Status:      ps5Status,
			CurrentPath: ps5Matched,
		})

		// 4. PowerShell 7+ (pwsh) Profile
		pwshProfile := filepath.Join(docsDir, "PowerShell", "Microsoft.PowerShell_profile.ps1")
		pwshStatus := StatusNotFound
		pwshMatched := ""
		if _, err := exec.LookPath("pwsh"); err == nil || fileOrParentExists(pwshProfile) {
			pwshStatus, pwshMatched = inspectManagedBlockFile(pwshProfile, psBlockStart, psBlockEnd, cliDir, false)
		}
		items = append(items, IntegrationItem{
			ID:          "shell:pwsh",
			Name:        "PowerShell 7+ (pwsh)",
			Category:    "shell",
			TargetPath:  pwshProfile,
			Status:      pwshStatus,
			CurrentPath: pwshMatched,
		})
	}

	// 5. Windows 命令提示字元 (CMD)：同步支援 Windows Terminal 設定檔與開始選單 Command Prompt.lnk
	cmdStatus, cmdMatched, cmdTargetDisplay := inspectCMDIntegration(cliDir)
	items = append(items, IntegrationItem{
		ID:          "shell:wt-cmd",
		Name:        i18n.T("Windows 命令提示字元 (CMD)"),
		Category:    "shell",
		TargetPath:  cmdTargetDisplay,
		Status:      cmdStatus,
		CurrentPath: cmdMatched,
		Note:        i18n.T("免管理員權限；同步調整 Windows Terminal 與開始選單 CMD 捷徑的啟動參數，可覆蓋系統舊版 PHP，移除 WinCMP 後不影響 CMD 開啟。"),
	})

	// 6. Git Bash (~/.bashrc)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		bashrc := filepath.Join(home, ".bashrc")
		gbStatus := StatusNotFound
		gbMatched := ""
		if hasGitBashInstalled() || fileExists(bashrc) {
			gbStatus, gbMatched = inspectManagedBlockFile(bashrc, bashBlockStart, bashBlockEnd, cliDir, true)
		}
		items = append(items, IntegrationItem{
			ID:          "shell:gitbash",
			Name:        "Git Bash (~/.bashrc)",
			Category:    "shell",
			TargetPath:  bashrc,
			Status:      gbStatus,
			CurrentPath: gbMatched,
		})
	}

	// 7. Windows 使用者級環境變數 (HKCU\Environment\Path，免管理員權限)
	userPathStatus, userPathMatched := inspectUserEnvPath(cliDir)
	items = append(items, IntegrationItem{
		ID:          "env:user-path",
		Name:        i18n.T("Windows 使用者環境變數 (User PATH)"),
		Category:    "env",
		TargetPath:  `HKCU\Environment\Path`,
		Status:      userPathStatus,
		CurrentPath: userPathMatched,
		Note:        i18n.T("免管理員權限；但若系統全域 PATH 已有舊版 PHP，Windows 會優先讀取系統 PATH。"),
	})

	return items
}

// ApplyIntegration 對指定整合目標套用（或更新）WinCMP CLI 路徑
func ApplyIntegration(baseDir string, id string, customIDESettings []string) error {
	target, err := resolveIntegrationByID(baseDir, id, customIDESettings)
	if err != nil {
		return err
	}
	cliDir := ShimDir(baseDir)

	switch target.Category {
	case "ide":
		return applyVSCodeSettings(target.TargetPath, cliDir, false)
	case "shell":
		if target.ID == "shell:wt-cmd" {
			return applyCMDIntegration(cliDir, false)
		}
		if target.ID == "shell:gitbash" {
			return applyManagedBlockFile(target.TargetPath, bashBlockStart, bashBlockEnd, renderBashManagedBlock(cliDir), false)
		}
		return applyManagedBlockFile(target.TargetPath, psBlockStart, psBlockEnd, renderPowerShellManagedBlock(cliDir), false)
	case "env":
		return updateUserEnvPath(cliDir, false)
	default:
		return fmt.Errorf("%s: %s", i18n.T("不支援的整合目標"), id)
	}
}

// RemoveIntegration 從指定整合目標乾淨移除 WinCMP CLI 路徑
func RemoveIntegration(baseDir string, id string, customIDESettings []string) error {
	target, err := resolveIntegrationByID(baseDir, id, customIDESettings)
	if err != nil {
		return err
	}
	cliDir := ShimDir(baseDir)

	switch target.Category {
	case "ide":
		return applyVSCodeSettings(target.TargetPath, cliDir, true)
	case "shell":
		if target.ID == "shell:wt-cmd" {
			return applyCMDIntegration(cliDir, true)
		}
		if target.ID == "shell:gitbash" {
			return applyManagedBlockFile(target.TargetPath, bashBlockStart, bashBlockEnd, "", true)
		}
		return applyManagedBlockFile(target.TargetPath, psBlockStart, psBlockEnd, "", true)
	case "env":
		return updateUserEnvPath(cliDir, true)
	default:
		return fmt.Errorf("%s: %s", i18n.T("不支援的整合目標"), id)
	}
}

// ValidateCustomIDESettingsPath 驗證使用者手動指定的 settings.json 路徑是否安全合法；
// 若檔案已存在，會進一步確認可讀取且為合法 JSON/JSONC 物件，提早攔截損毀或選錯的非設定檔。
func ValidateCustomIDESettingsPath(rawPath string) (string, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", fmt.Errorf("%s", i18n.T("路徑不能為空"))
	}
	if !filepath.IsAbs(trimmed) {
		return "", fmt.Errorf("%s", i18n.T("請選擇絕對路徑的 settings.json 檔案"))
	}
	cleaned := filepath.Clean(trimmed)
	if !strings.EqualFold(filepath.Ext(cleaned), ".json") {
		return "", fmt.Errorf("%s", i18n.T("僅支援選擇 .json 格式的 IDE 設定檔"))
	}
	info, err := os.Stat(cleaned)
	if err == nil {
		if info.IsDir() {
			return "", fmt.Errorf("%s", i18n.T("選擇的路徑是資料夾而非檔案"))
		}
		data, readErr := os.ReadFile(cleaned)
		if readErr != nil {
			return "", fmt.Errorf("%s: %w", i18n.T("無法讀取選擇的設定檔，請確認檔案未被佔用且具備讀取權限"), readErr)
		}
		body := strings.TrimSpace(strings.TrimPrefix(string(data), "\uFEFF"))
		if body != "" {
			var root map[string]any
			if jsonErr := json.Unmarshal([]byte(StripJSONC(body)), &root); jsonErr != nil || root == nil {
				return "", fmt.Errorf("%s", i18n.T("選擇的 JSON 檔案格式無效或頂層非物件（{ ... }），請確認是否為有效的 IDE settings.json"))
			}
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("%s: %w", i18n.T("無法存取選擇的設定檔"), err)
	}
	return cleaned, nil
}

// DiagnoseEnvironment 檢查目前系統環境中的 php 解析順序與 Machine PATH 衝突狀況
func DiagnoseEnvironment(baseDir string) EnvDiagnosis {
	cliDir := filepath.Clean(ShimDir(baseDir))
	diag := EnvDiagnosis{
		ShimDir: cliDir,
	}

	// 1. 讀取 Machine PATH（唯讀）檢查是否有外部 PHP 會搶先於 User PATH
	if machinePath, err := readRegistryPath(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`); err == nil {
		for _, dir := range splitPathDirs(machinePath) {
			if strings.EqualFold(filepath.Clean(dir), cliDir) {
				continue
			}
			for _, candidate := range []string{"php.exe", "php.cmd", "php.bat"} {
				full := filepath.Join(dir, candidate)
				if info, statErr := os.Stat(full); statErr == nil && !info.IsDir() {
					diag.SystemPHPPaths = append(diag.SystemPHPPaths, full)
					break
				}
			}
		}
		diag.HasSystemPHPConflict = len(diag.SystemPHPPaths) > 0
	}

	// 2. 透過 where.exe php 檢查目前行程繼承的 PATH 命中結果
	cmd := exec.Command("where.exe", "php")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	if out, err := cmd.Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			p := strings.TrimSpace(line)
			if p == "" {
				continue
			}
			diag.DetectedPHPPaths = append(diag.DetectedPHPPaths, p)
		}
	}

	if len(diag.DetectedPHPPaths) > 0 {
		diag.ActiveWherePHP = diag.DetectedPHPPaths[0]
		if strings.EqualFold(filepath.Clean(filepath.Dir(diag.ActiveWherePHP)), cliDir) {
			diag.ActiveIsWinCMP = true
		}
	}

	return diag
}

func resolveIntegrationByID(baseDir string, id string, customIDESettings []string) (IntegrationItem, error) {
	items := ListIntegrations(baseDir, customIDESettings)
	for _, it := range items {
		if it.ID == id {
			return it, nil
		}
	}
	return IntegrationItem{}, fmt.Errorf("%s: %s", i18n.T("找不到對應的整合項目"), id)
}

func inspectSettingsFile(settingsPath string, cliDir string) (IntegrationStatus, string) {
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		return StatusNotIntegrated, ""
	}
	status, matched, err := InspectVSCodeSettingsPATH(string(data), cliDir)
	if err != nil {
		return StatusNotIntegrated, ""
	}
	return status, matched
}

func applyVSCodeSettings(settingsPath string, cliDir string, remove bool) error {
	var src string
	if data, err := os.ReadFile(settingsPath); err == nil {
		src = string(data)
		// 寫入前備份原始檔案
		_ = backupFileOnce(settingsPath, data)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("%s: %w", i18n.T("讀取 IDE settings.json 失敗"), err)
	} else if remove {
		return nil
	}

	updated, changed, err := PatchVSCodeSettingsPATH(src, cliDir, remove)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("更新 IDE settings.json 失敗"), err)
	}
	if !changed {
		return nil
	}
	return atomicWriteFile(settingsPath, []byte(updated), 0644)
}

// renderPowerShellManagedBlock 產生帶去重前置邏輯的 PowerShell Profile 區塊
func renderPowerShellManagedBlock(cliDir string) string {
	escaped := strings.ReplaceAll(filepath.Clean(cliDir), `"`, "`\"")
	return strings.Join([]string{
		psBlockStart,
		`$__wincmpCli = "` + escaped + `"`,
		`if (Test-Path $__wincmpCli) {`,
		`    $__parts = @($env:PATH -split ';' | Where-Object { $_ -and ($_.TrimEnd('\') -ine $__wincmpCli.TrimEnd('\')) })`,
		`    $env:PATH = "$__wincmpCli;" + ($__parts -join ';')`,
		`}`,
		`Remove-Variable __wincmpCli, __parts -ErrorAction SilentlyContinue`,
		psBlockEnd,
	}, "\r\n")
}

// renderBashManagedBlock 產生 Git Bash (~/.bashrc) 的 Managed Block
func renderBashManagedBlock(cliDir string) string {
	posixDir := toGitBashExportPath(filepath.Clean(cliDir))
	return strings.Join([]string{
		bashBlockStart,
		`__wincmp_cli="` + escapePOSIXDoubleQuoted(posixDir) + `"`,
		`if [ -d "$__wincmp_cli" ]; then`,
		`  case ":$PATH:" in`,
		`    *":$__wincmp_cli:"*) ;;`,
		`    *) export PATH="$__wincmp_cli:$PATH" ;;`,
		`  esac`,
		`fi`,
		`unset __wincmp_cli`,
		bashBlockEnd,
	}, "\n")
}

// toGitBashExportPath 將 C:\foo\bar 轉為 /c/foo/bar 供 Git Bash PATH 使用
func toGitBashExportPath(winPath string) string {
	slash := filepath.ToSlash(winPath)
	if len(slash) >= 2 && slash[1] == ':' {
		drive := strings.ToLower(string(slash[0]))
		return "/" + drive + slash[2:]
	}
	return slash
}

var managedBlockPathRegex = regexp.MustCompile(`(?m)(?:\$__wincmpCli|__wincmp_cli)\s*=\s*"([^"]+)"`)

func inspectManagedBlockFile(filePath, startMarker, endMarker, cliDir string, isBash bool) (IntegrationStatus, string) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return StatusNotIntegrated, ""
	}
	content := string(data)
	sIdx := strings.Index(content, startMarker)
	eIdx := strings.Index(content, endMarker)
	if sIdx < 0 || eIdx < 0 || eIdx <= sIdx {
		return StatusNotIntegrated, ""
	}
	block := content[sIdx : eIdx+len(endMarker)]
	expected := filepath.Clean(cliDir)
	if isBash {
		expected = toGitBashExportPath(expected)
	}
	if m := managedBlockPathRegex.FindStringSubmatch(block); len(m) >= 2 {
		recorded := strings.TrimSpace(m[1])
		if strings.EqualFold(strings.TrimRight(recorded, `\/`), strings.TrimRight(expected, `\/`)) {
			return StatusIntegrated, recorded
		}
		return StatusOutdated, recorded
	}
	return StatusOutdated, ""
}

func applyManagedBlockFile(filePath, startMarker, endMarker, newBlock string, remove bool) error {
	var original string
	if data, err := os.ReadFile(filePath); err == nil {
		original = string(data)
		_ = backupFileOnce(filePath, data)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("%s: %w", i18n.T("讀取設定檔失敗"), err)
	} else if remove {
		return nil
	}

	lineEnding := "\r\n"
	if strings.Contains(original, "\n") && !strings.Contains(original, "\r\n") {
		lineEnding = "\n"
	} else if startMarker == bashBlockStart && original == "" {
		lineEnding = "\n"
	}

	updated := replaceOrRemoveManagedBlock(original, startMarker, endMarker, newBlock, remove, lineEnding)
	if updated == original {
		return nil
	}
	return atomicWriteFile(filePath, []byte(updated), 0644)
}

// replaceOrRemoveManagedBlock 精準替換或移除起訖標記之間的 Managed Block，不影響檔內其他內容
func replaceOrRemoveManagedBlock(content, startMarker, endMarker, newBlock string, remove bool, lineEnding string) string {
	sIdx := strings.Index(content, startMarker)
	eIdx := strings.Index(content, endMarker)

	if sIdx >= 0 && eIdx > sIdx {
		blockEnd := eIdx + len(endMarker)
		if remove {
			// 一併清除多餘的相鄰換行
			before := strings.TrimRight(content[:sIdx], "\r\n")
			after := strings.TrimLeft(content[blockEnd:], "\r\n")
			if before == "" && after == "" {
				return ""
			}
			if before == "" {
				return after
			}
			if after == "" {
				return before + lineEnding
			}
			return before + lineEnding + lineEnding + after
		}
		return content[:sIdx] + newBlock + content[blockEnd:]
	}

	if remove {
		return content
	}

	trimmed := strings.TrimRight(content, "\r\n")
	if trimmed == "" {
		return newBlock + lineEnding
	}
	return trimmed + lineEnding + lineEnding + newBlock + lineEnding
}

// inspectUserEnvPath 檢查 HKCU\Environment\Path 的整合狀態
func inspectUserEnvPath(cliDir string) (IntegrationStatus, string) {
	val, err := readRegistryPath(registry.CURRENT_USER, `Environment`)
	if err != nil {
		return StatusNotIntegrated, ""
	}
	return classifyPathList(val, cliDir), findMatchedWinCMPPathEntry(val, cliDir)
}

// updateUserEnvPath 安全更新當前使用者的 HKCU\Environment\Path（絕不碰 HKLM 系統全域 PATH）
func updateUserEnvPath(cliDir string, remove bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("開啟使用者環境變數登錄檔失敗"), err)
	}
	defer k.Close()

	oldVal, valType, err := k.GetStringValue("Path")
	if err != nil && err != registry.ErrNotExist {
		return fmt.Errorf("%s: %w", i18n.T("讀取使用者 PATH 失敗"), err)
	}
	if err == registry.ErrNotExist {
		valType = registry.EXPAND_SZ
		oldVal = ""
	}

	cleanTarget := filepath.Clean(cliDir)
	parts := strings.Split(oldVal, ";")
	filtered := make([]string, 0, len(parts)+1)
	for _, raw := range parts {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if isSameOrLegacyWinCMPCliPath(item, cleanTarget) {
			continue
		}
		filtered = append(filtered, item)
	}

	var newVal string
	if remove {
		newVal = strings.Join(filtered, ";")
	} else {
		newVal = strings.Join(append([]string{cleanTarget}, filtered...), ";")
	}

	if newVal == oldVal {
		return nil
	}

	if valType == registry.EXPAND_SZ {
		err = k.SetExpandStringValue("Path", newVal)
	} else {
		err = k.SetStringValue("Path", newVal)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("寫入使用者 PATH 失敗"), err)
	}

	broadcastEnvChange()
	return nil
}

func readRegistryPath(root registry.Key, subkey string) (string, error) {
	k, err := registry.OpenKey(root, subkey, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	val, _, err := k.GetStringValue("Path")
	return val, err
}

// broadcastEnvChange 透過 WM_SETTINGCHANGE 廣播環境變數變更，讓新開終端立即生效
func broadcastEnvChange() {
	user32 := syscall.NewLazyDLL("user32.dll")
	sendMsgTimeout := user32.NewProc("SendMessageTimeoutW")
	const (
		hwndBroadcast   = 0xffff
		wmSettingChange = 0x001A
		smtoAbortIfHung = 0x0002
	)
	envStr, _ := syscall.UTF16PtrFromString("Environment")
	var result uintptr
	_, _, _ = sendMsgTimeout.Call(
		hwndBroadcast,
		wmSettingChange,
		0,
		uintptr(unsafe.Pointer(envStr)),
		smtoAbortIfHung,
		1500,
		uintptr(unsafe.Pointer(&result)),
	)
}

// resolveDocumentsDir 解析 Windows「文件」資料夾，正確支援 OneDrive 重導向
func resolveDocumentsDir() string {
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if val, _, err := k.GetStringValue("Personal"); err == nil && strings.TrimSpace(val) != "" {
			expanded := expandWindowsEnvVars(val)
			if expanded != "" {
				return filepath.Clean(expanded)
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "Documents")
	}
	return ""
}

func expandWindowsEnvVars(s string) string {
	re := regexp.MustCompile(`%([^%]+)%`)
	return re.ReplaceAllStringFunc(s, func(match string) string {
		key := match[1 : len(match)-1]
		if v := os.Getenv(key); v != "" {
			return v
		}
		return match
	})
}

func hasGitBashInstalled() bool {
	candidates := []string{
		`C:\Program Files\Git\bin\bash.exe`,
		`C:\Program Files (x86)\Git\bin\bash.exe`,
	}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		candidates = append(candidates, filepath.Join(localAppData, "Programs", "Git", "bin", "bash.exe"))
	}
	for _, p := range candidates {
		if fileExists(p) {
			return true
		}
	}
	return false
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func fileOrParentExists(p string) bool {
	if fileExists(p) {
		return true
	}
	info, err := os.Stat(filepath.Dir(p))
	return err == nil && info.IsDir()
}

func splitPathDirs(pathEnv string) []string {
	raw := strings.Split(pathEnv, ";")
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		expanded := expandWindowsEnvVars(trimmed)
		out = append(out, expanded)
	}
	return out
}

func inferCustomIDEName(settingsPath string) string {
	// 嘗試從 .../AppName/User/settings.json 推導 IDE 名稱
	userDir := filepath.Dir(settingsPath)
	parentDir := filepath.Dir(userDir)
	if strings.EqualFold(filepath.Base(userDir), "User") {
		if appName := filepath.Base(parentDir); appName != "" && appName != "." && appName != string(filepath.Separator) {
			return appName + " (Custom)"
		}
	}
	return filepath.Base(settingsPath)
}

// backupFileOnce 僅於尚未存在 .wincmp.bak 時建立備份，確保永遠保留使用者初次修改前的原始檔案
func backupFileOnce(path string, content []byte) error {
	bakPath := path + ".wincmp.bak"
	if fileExists(bakPath) {
		return nil
	}
	return os.WriteFile(bakPath, content, 0644)
}
