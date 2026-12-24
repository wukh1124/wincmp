package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"wincmp/internal/i18n"
)

const (
	// wtCMDProfileGUID 為 Windows Terminal 內建「命令提示字元 (Command Prompt)」的官方固定 GUID
	wtCMDProfileGUID        = "{0caa0dad-35be-5f56-a8ff-afceeeaa6101}"
	wtDefaultCMDCommandline = `%SystemRoot%\System32\cmd.exe`
)

// wtManagedCMDRegex 嚴格比對由 WinCMP 產生的 Windows Terminal CMD 受管啟動命令列
var wtManagedCMDRegex = regexp.MustCompile(`(?i)^\s*(?:%SystemRoot%\\System32\\cmd\.exe|cmd\.exe)\s+/k\s+if\s+exist\s+"([^"]+)"\s+set\s+"PATH=([^;"]+);%PATH%"\s*$`)

// jsonValueSpan 描述 JSON 陣列中單一元素在原文內的位元組區間
type jsonValueSpan struct {
	Start int
	End   int
}

// detectWindowsTerminalSettingsPath 依序偵測本機 Windows Terminal 的 settings.json 路徑
// 若系統未安裝或找不到設定檔則回傳空字串
func detectWindowsTerminalSettingsPath() string {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		return ""
	}

	candidates := []string{
		filepath.Join(localAppData, "Packages", "Microsoft.WindowsTerminal_8wekyb3d8bbwe", "LocalState", "settings.json"),
	}

	// 兼容不同套件尾碼的 Store 正式版
	if matches, err := filepath.Glob(filepath.Join(localAppData, "Packages", "Microsoft.WindowsTerminal_*", "LocalState", "settings.json")); err == nil {
		sort.Strings(matches)
		candidates = append(candidates, matches...)
	}

	candidates = append(candidates,
		filepath.Join(localAppData, "Packages", "Microsoft.WindowsTerminalPreview_8wekyb3d8bbwe", "LocalState", "settings.json"),
		filepath.Join(localAppData, "Microsoft", "Windows Terminal", "settings.json"),
	)

	seen := make(map[string]bool, len(candidates))
	for _, p := range candidates {
		cleaned := filepath.Clean(p)
		lower := strings.ToLower(cleaned)
		if seen[lower] {
			continue
		}
		seen[lower] = true
		if fileExists(cleaned) {
			return cleaned
		}
	}
	return ""
}

// renderWindowsTerminalCMDCommandline 產生安全且具容錯能力的 Windows Terminal CMD 啟動命令列
// 當 WinCMP 移除或搬遷時，if exist 會自動略過，完全不影響 CMD 正常開啟
func renderWindowsTerminalCMDCommandline(cliDir string) (string, error) {
	cleanDir := filepath.Clean(strings.TrimSpace(cliDir))
	if cleanDir == "" || cleanDir == "." {
		return "", fmt.Errorf("%s", i18n.T("CLI 目錄路徑無效"))
	}
	// 零信任字元檢查：禁止任何可能在 cmd.exe /k 引發命令注入或跳脫異常的字元
	if strings.ContainsAny(cleanDir, "\"\r\n&|<>^%") {
		return "", fmt.Errorf("%s", i18n.T("WinCMP CLI 路徑包含不支援的特殊字元，無法寫入 CMD 啟動命令列"))
	}
	return fmt.Sprintf(`%s /k if exist "%s" set "PATH=%s;%%PATH%%"`, wtDefaultCMDCommandline, cleanDir, cleanDir), nil
}

// extractWinCMPDirFromWTCMD 判斷 commandline 是否為 WinCMP 受管格式，並擷取其中記錄的 CLI 路徑
func extractWinCMPDirFromWTCMD(commandline string) (string, bool) {
	m := wtManagedCMDRegex.FindStringSubmatch(commandline)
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

// isDefaultWTCMDCommandline 判斷 commandline 是否為 Windows Terminal 預設（未客製化）的 cmd.exe 啟動指令
func isDefaultWTCMDCommandline(commandline string) bool {
	trimmed := strings.TrimSpace(commandline)
	trimmed = strings.Trim(trimmed, `"`)
	trimmed = strings.TrimSpace(trimmed)
	if trimmed == "" {
		return true
	}
	defaults := []string{
		`%SystemRoot%\System32\cmd.exe`,
		`%windir%\System32\cmd.exe`,
		`%ComSpec%`,
		`C:\Windows\System32\cmd.exe`,
		`cmd.exe`,
		`cmd`,
	}
	for _, d := range defaults {
		if strings.EqualFold(trimmed, d) {
			return true
		}
	}
	return false
}

// InspectWindowsTerminalCMD 讀取 Windows Terminal settings.json（支援 JSONC），檢查內建 CMD 設定檔的整合狀態
func InspectWindowsTerminalCMD(src string, wincmpCliDir string) (IntegrationStatus, string, error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(src, "\uFEFF"))
	if trimmed == "" {
		return StatusNotIntegrated, "", nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(StripJSONC(trimmed)), &root); err != nil {
		return StatusNotIntegrated, "", fmt.Errorf("Windows Terminal settings.json 格式無法解析: %w", err)
	}

	var list []any
	switch p := root["profiles"].(type) {
	case map[string]any:
		if rawList, ok := p["list"].([]any); ok {
			list = rawList
		}
	case []any:
		list = p
	}

	target := strings.TrimRight(filepath.Clean(strings.TrimSpace(wincmpCliDir)), `\/`)
	for _, item := range list {
		prof, ok := item.(map[string]any)
		if !ok {
			continue
		}
		guid, _ := prof["guid"].(string)
		if !strings.EqualFold(strings.TrimSpace(guid), wtCMDProfileGUID) {
			continue
		}
		cmdline, _ := prof["commandline"].(string)
		if recorded, ok := extractWinCMPDirFromWTCMD(cmdline); ok {
			cleanedRec := strings.TrimRight(filepath.Clean(strings.TrimSpace(recorded)), `\/`)
			if strings.EqualFold(cleanedRec, target) {
				return StatusIntegrated, recorded, nil
			}
			return StatusOutdated, recorded, nil
		}
		return StatusNotIntegrated, "", nil
	}
	return StatusNotIntegrated, "", nil
}

// PatchWindowsTerminalCMD 以保留既有 JSONC 註解與格式的方式修補 Windows Terminal 內建 CMD 設定檔
// remove=false 為套用/更新 WinCMP 受管命令列；remove=true 為乾淨還原預設 %SystemRoot%\System32\cmd.exe
func PatchWindowsTerminalCMD(src string, wincmpCliDir string, remove bool) (string, bool, error) {
	hasBOM := strings.HasPrefix(src, "\uFEFF")
	body := strings.TrimPrefix(src, "\uFEFF")

	lineEnding := "\n"
	if strings.Contains(body, "\r\n") {
		lineEnding = "\r\n"
	}

	rootStart := skipTrivia(body, 0)
	if rootStart >= len(body) || body[rootStart] != '{' {
		return "", false, fmt.Errorf("%s", i18n.T("Windows Terminal settings.json 頂層必須為 JSON 物件"))
	}

	rootSpan, err := parseJSONObjectSpan(body, rootStart)
	if err != nil {
		return "", false, err
	}

	cmdProfileSpan, err := findWTCMDProfileSpan(body, rootSpan)
	if err != nil {
		return "", false, err
	}
	if cmdProfileSpan == nil {
		if remove {
			return src, false, nil
		}
		return "", false, fmt.Errorf("%s", i18n.T("在 Windows Terminal settings.json 中找不到內建 CMD 設定檔"))
	}

	var cmdMember *jsonObjMember
	for i := range cmdProfileSpan.Members {
		if cmdProfileSpan.Members[i].Key == "commandline" {
			cmdMember = &cmdProfileSpan.Members[i]
			break
		}
	}

	var patched string
	var changed bool

	if remove {
		if cmdMember == nil {
			return src, false, nil
		}
		var oldCmd string
		if err := json.Unmarshal([]byte(cmdMember.ValRaw), &oldCmd); err != nil {
			return "", false, fmt.Errorf("無法解析 Windows Terminal commandline 值: %w", err)
		}
		if _, managed := extractWinCMPDirFromWTCMD(oldCmd); !managed {
			return src, false, nil
		}
		restoredJSON, _ := json.Marshal(wtDefaultCMDCommandline)
		patched = body[:cmdMember.ValStart] + string(restoredJSON) + body[cmdMember.ValEnd:]
		changed = true
	} else {
		desiredCmd, err := renderWindowsTerminalCMDCommandline(wincmpCliDir)
		if err != nil {
			return "", false, err
		}
		desiredJSON, _ := json.Marshal(desiredCmd)

		if cmdMember == nil {
			innerIndent := detectNestedIndent(body, cmdProfileSpan)
			entry := fmt.Sprintf(`%s"commandline": %s`, innerIndent, string(desiredJSON))
			patched = insertMemberIntoObject(body, cmdProfileSpan, entry, lineEnding)
			changed = true
		} else {
			var oldCmd string
			if err := json.Unmarshal([]byte(cmdMember.ValRaw), &oldCmd); err != nil {
				return "", false, fmt.Errorf("無法解析 Windows Terminal commandline 值: %w", err)
			}
			if oldCmd == desiredCmd {
				return src, false, nil
			}
			if !isDefaultWTCMDCommandline(oldCmd) {
				if _, managed := extractWinCMPDirFromWTCMD(oldCmd); !managed {
					return "", false, fmt.Errorf("%s", i18n.T("偵測到 Windows Terminal 的 CMD 設定檔已有自訂 commandline，為避免覆蓋原設定，請手動調整"))
				}
			}
			patched = body[:cmdMember.ValStart] + string(desiredJSON) + body[cmdMember.ValEnd:]
			changed = true
		}
	}

	if !changed {
		return src, false, nil
	}

	// 寫前自檢：確保修補後去除 JSONC 註解仍為合法 JSON，避免損毀使用者終端機設定
	var verify map[string]any
	if err := json.Unmarshal([]byte(StripJSONC(patched)), &verify); err != nil {
		return "", false, fmt.Errorf("修補後 JSONC 校驗失敗，已中止寫入以保護原檔: %w", err)
	}

	if hasBOM {
		patched = "\uFEFF" + patched
	}
	return patched, true, nil
}

// findWTCMDProfileSpan 在 rootSpan 的 profiles.list（或舊版 profiles 陣列）中精準定位內建 CMD 設定檔的物件區間
func findWTCMDProfileSpan(src string, rootSpan *jsonObjectSpan) (*jsonObjectSpan, error) {
	var profilesMember *jsonObjMember
	for i := range rootSpan.Members {
		if rootSpan.Members[i].Key == "profiles" {
			profilesMember = &rootSpan.Members[i]
			break
		}
	}
	if profilesMember == nil || profilesMember.ValStart >= len(src) {
		return nil, nil
	}

	arrayOpen := -1
	switch src[profilesMember.ValStart] {
	case '{':
		profilesSpan, err := parseJSONObjectSpan(src, profilesMember.ValStart)
		if err != nil {
			return nil, err
		}
		for i := range profilesSpan.Members {
			if profilesSpan.Members[i].Key == "list" {
				if profilesSpan.Members[i].ValStart < len(src) && src[profilesSpan.Members[i].ValStart] == '[' {
					arrayOpen = profilesSpan.Members[i].ValStart
				}
				break
			}
		}
	case '[':
		arrayOpen = profilesMember.ValStart
	}
	if arrayOpen < 0 {
		return nil, nil
	}

	elemSpans, err := parseJSONArrayElementSpans(src, arrayOpen)
	if err != nil {
		return nil, err
	}

	for _, elem := range elemSpans {
		if elem.Start >= len(src) || src[elem.Start] != '{' {
			continue
		}
		profSpan, err := parseJSONObjectSpan(src, elem.Start)
		if err != nil {
			return nil, err
		}
		for _, m := range profSpan.Members {
			if m.Key != "guid" {
				continue
			}
			var guid string
			if err := json.Unmarshal([]byte(m.ValRaw), &guid); err == nil {
				if strings.EqualFold(strings.TrimSpace(guid), wtCMDProfileGUID) {
					return profSpan, nil
				}
			}
		}
	}
	return nil, nil
}

// parseJSONArrayElementSpans 解析位於 openBracket 的 JSON 陣列中所有直接元素的位置區間
func parseJSONArrayElementSpans(src string, openBracket int) ([]jsonValueSpan, error) {
	n := len(src)
	if openBracket >= n || src[openBracket] != '[' {
		return nil, fmt.Errorf("預期陣列開頭 '['")
	}
	var spans []jsonValueSpan
	i := skipTrivia(src, openBracket+1)

	for i < n {
		if src[i] == ']' {
			return spans, nil
		}
		valStart := i
		valEnd, err := scanJSONValue(src, valStart)
		if err != nil {
			return nil, err
		}
		spans = append(spans, jsonValueSpan{Start: valStart, End: valEnd})
		i = skipTrivia(src, valEnd)
		if i < n && src[i] == ',' {
			i = skipTrivia(src, i+1)
			continue
		}
		if i < n && src[i] == ']' {
			return spans, nil
		}
		return nil, fmt.Errorf("陣列元素後方缺少逗號或結束括號 (offset %d)", i)
	}
	return nil, fmt.Errorf("JSON 陣列未正確閉合")
}

func inspectWindowsTerminalSettingsFile(settingsPath string, cliDir string) (IntegrationStatus, string) {
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		return StatusNotIntegrated, ""
	}
	status, matched, err := InspectWindowsTerminalCMD(string(data), cliDir)
	if err != nil {
		return StatusNotIntegrated, ""
	}
	return status, matched
}

func applyWindowsTerminalCMDSettings(settingsPath string, cliDir string, remove bool) error {
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		if os.IsNotExist(err) && remove {
			return nil
		}
		return fmt.Errorf("%s: %w", i18n.T("讀取 Windows Terminal settings.json 失敗"), err)
	}
	_ = backupFileOnce(settingsPath, data)

	updated, changed, err := PatchWindowsTerminalCMD(string(data), cliDir, remove)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("更新 Windows Terminal settings.json 失敗"), err)
	}
	if !changed {
		return nil
	}
	return atomicWriteFile(settingsPath, []byte(updated), 0644)
}

// inspectCMDIntegration 綜合檢查 Windows Terminal CMD 設定檔與開始選單 Command Prompt.lnk 的整合狀態
func inspectCMDIntegration(cliDir string) (IntegrationStatus, string, string) {
	wtPath := detectWindowsTerminalSettingsPath()
	lnkPath := detectStartMenuCMDShortcutPath()

	var targets []string
	var statuses []IntegrationStatus
	var matched string

	if wtPath != "" {
		targets = append(targets, wtPath)
		st, rec := inspectWindowsTerminalSettingsFile(wtPath, cliDir)
		statuses = append(statuses, st)
		if rec != "" {
			matched = rec
		}
	}
	if lnkPath != "" {
		targets = append(targets, lnkPath)
		st, rec := InspectCMDShortcut(lnkPath, cliDir)
		statuses = append(statuses, st)
		if rec != "" && (matched == "" || st == StatusOutdated) {
			matched = rec
		}
	}

	if len(targets) == 0 {
		fallback := ""
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			fallback = filepath.Join(localAppData, "Packages", "Microsoft.WindowsTerminal_8wekyb3d8bbwe", "LocalState", "settings.json")
		}
		return StatusNotFound, "", fallback
	}

	displayTarget := strings.Join(targets, " + ")

	integratedCount := 0
	outdatedCount := 0
	for _, st := range statuses {
		switch st {
		case StatusIntegrated:
			integratedCount++
		case StatusOutdated:
			outdatedCount++
		}
	}

	if outdatedCount > 0 {
		return StatusOutdated, matched, displayTarget
	}
	if integratedCount == len(statuses) {
		return StatusIntegrated, matched, displayTarget
	}
	// 其中一個目標已整合、另一個尚未整合（例如只套用了 WT 尚未套用開始選單捷徑）時，
	// 標記為 StatusOutdated，讓使用者可一鍵點「更新路徑」補齊或直接「移除」
	if integratedCount > 0 {
		return StatusOutdated, matched, displayTarget
	}
	return StatusNotIntegrated, "", displayTarget
}

// applyCMDIntegration 同步對已偵測到的 Windows Terminal 與開始選單 CMD 捷徑套用或移除 WinCMP 啟動參數
func applyCMDIntegration(cliDir string, remove bool) error {
	wtPath := detectWindowsTerminalSettingsPath()
	lnkPath := detectStartMenuCMDShortcutPath()

	if wtPath == "" && lnkPath == "" {
		if remove {
			return nil
		}
		return fmt.Errorf("%s", i18n.T("找不到可整合的 Windows Terminal 或開始選單 CMD 捷徑"))
	}

	if wtPath != "" {
		if err := applyWindowsTerminalCMDSettings(wtPath, cliDir, remove); err != nil {
			return err
		}
	}
	if lnkPath != "" {
		if err := applyStartMenuCMDShortcut(lnkPath, cliDir, remove); err != nil {
			return err
		}
	}
	return nil
}
