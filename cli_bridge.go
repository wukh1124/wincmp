package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"wincmp/internal/cli"
	"wincmp/internal/config"
	"wincmp/internal/i18n"
	"wincmp/internal/scanner"
)

// CLIStatusSnapshot 封裝 CLI Shim 設定、當前已同步版本/別名、外部整合狀態與環境診斷
type CLIStatusSnapshot struct {
	Settings     config.CLISettings    `json:"settings"`
	Sync         cli.SyncResult        `json:"sync"`
	Integrations []cli.IntegrationItem `json:"integrations"`
	Diagnosis    cli.EnvDiagnosis      `json:"diagnosis"`
}

// emitCLIStatusChanged 統一向前端推播 CLI 預設版本與啟用狀態變更事件
func (a *App) emitCLIStatusChanged(res *cli.SyncResult, enabled bool) {
	defaultPHP := ""
	defaultVer := ""
	if res != nil {
		defaultPHP = res.DefaultPHP
		defaultVer = res.DefaultVersion
	}
	a.emitEvent("cli_status_changed", map[string]any{
		"default_php":     defaultPHP,
		"default_version": defaultVer,
		"enabled":         enabled,
	})
}

// computeCLISyncFingerprint 計算影響 CLI Shim 的本機檔案與目錄輕量指紋，用於判斷是否需要自動重掃與重建
// 回傳 (完整指紋, bin/php 與 bin/composer 專屬指紋)
func computeCLISyncFingerprint(baseDir string) (string, string) {
	var binSb strings.Builder
	appendBinSubdirFingerprint(&binSb, filepath.Join(baseDir, "bin", "php"), []string{"php.exe", "php-cgi.exe"})
	binSb.WriteByte('|')
	appendBinSubdirFingerprint(&binSb, filepath.Join(baseDir, "bin", "composer"), []string{"composer.phar"})
	binFP := binSb.String()

	var fullSb strings.Builder
	fullSb.WriteString(binFP)
	fullSb.WriteByte('|')
	appendFileStatFingerprint(&fullSb, filepath.Join(baseDir, "conf", "php", "php.ini"))
	fullSb.WriteByte('|')
	appendFileStatFingerprint(&fullSb, filepath.Join(baseDir, "conf", "ssl", "cacert.pem"))
	fullSb.WriteByte('|')
	// 偵測終端執行 wincmp-php use 後寫入的 .active_php 內容
	fullSb.WriteString("active=")
	fullSb.WriteString(cli.ReadActivePHP(baseDir))
	fullSb.WriteByte('|')
	// 若使用者清空或誤刪 bin/cli 核心 Shim 檔，巡檢可自動自癒重建
	shimDir := cli.ShimDir(baseDir)
	appendFileStatFingerprint(&fullSb, filepath.Join(shimDir, "php.cmd"))
	fullSb.WriteByte('|')
	appendFileStatFingerprint(&fullSb, filepath.Join(shimDir, ".branches.tsv"))

	return fullSb.String(), binFP
}

func appendBinSubdirFingerprint(sb *strings.Builder, dir string, markers []string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		sb.WriteString("missing")
		return
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		fullPath := filepath.Join(dir, name)
		info, statErr := os.Stat(fullPath)
		if statErr != nil {
			continue
		}
		sb.WriteString(name)
		sb.WriteByte(':')
		if info.IsDir() {
			sb.WriteByte('d')
			for _, m := range markers {
				if mi, err := os.Stat(filepath.Join(fullPath, m)); err == nil && !mi.IsDir() {
					sb.WriteByte(',')
					sb.WriteString(m)
					sb.WriteByte('=')
					sb.WriteString(strconv.FormatInt(mi.Size(), 10))
					sb.WriteByte('@')
					sb.WriteString(strconv.FormatInt(mi.ModTime().UnixNano(), 10))
				}
			}
		} else {
			sb.WriteString(strconv.FormatInt(info.Size(), 10))
			sb.WriteByte('@')
			sb.WriteString(strconv.FormatInt(info.ModTime().UnixNano(), 10))
		}
		sb.WriteByte(';')
	}
}

func appendFileStatFingerprint(sb *strings.Builder, filePath string) {
	info, err := os.Stat(filePath)
	if err != nil {
		sb.WriteString("-")
		return
	}
	sb.WriteString(strconv.FormatInt(info.Size(), 10))
	sb.WriteByte('@')
	sb.WriteString(strconv.FormatInt(info.ModTime().UnixNano(), 10))
}

// recordCLISyncFingerprintUnsafe 紀錄當前檔案指紋（呼叫端須已持有 cliSyncMu）
func (a *App) recordCLISyncFingerprintUnsafe() {
	fp, binFP := computeCLISyncFingerprint(a.baseDir)
	a.cliLastFingerprint = fp
	a.cliLastBinFingerprint = binFP
}

// checkAndAutoSyncCLI 檢查 CLI 相依檔案與目錄指紋，僅在發生變更時自動重掃並同步 Shim
func (a *App) checkAndAutoSyncCLI() bool {
	if a.captureReadOnly || a.appCfg == nil {
		return false
	}

	a.saveStateMu.Lock()
	enabled := a.appCfg.Global.CLI.Enabled
	a.saveStateMu.Unlock()
	if !enabled {
		return false
	}

	a.cliSyncMu.Lock()
	defer a.cliSyncMu.Unlock()

	fp, binFP := computeCLISyncFingerprint(a.baseDir)
	if a.cliLastFingerprint != "" && fp == a.cliLastFingerprint {
		return false
	}

	binChanged := a.cliLastBinFingerprint == "" || binFP != a.cliLastBinFingerprint
	if binChanged {
		scanner.InvalidateScanCache()
		if scanRes, err := scanner.ScanBinDir(a.baseDir); err == nil {
			a.scanMu.Lock()
			a.scanRes = scanRes
			a.scanMu.Unlock()
		}
	}

	res, err := a.syncCLIShimsInternal(true)
	if err != nil {
		a.handleErrorLog("system", i18n.T("自動同步 PHP CLI Shim 失敗"), err)
		return false
	}

	a.recordCLISyncFingerprintUnsafe()
	a.emitCLIStatusChanged(res, true)
	return true
}

// startCLIAutoSyncWatcher 背景每 4 秒輕量巡檢 CLI 相關檔案與目錄指紋，偵測變動即自動同步 Shim
func (a *App) startCLIAutoSyncWatcher() {
	if a.captureReadOnly {
		return
	}
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()

	for {
		if a.ctx == nil {
			return
		}
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			a.quittingMu.RLock()
			quitting := a.quitting
			a.quittingMu.RUnlock()
			if quitting {
				return
			}
			a.checkAndAutoSyncCLI()
		}
	}
}

// syncCLIShimsOnScan 在背景啟動掃描、手動掃描或依賴安裝/移除後自動同步 bin/cli Shim
func (a *App) syncCLIShimsOnScan() {
	if a.captureReadOnly || a.appCfg == nil {
		return
	}
	a.cliSyncMu.Lock()
	res, err := a.syncCLIShimsInternal(true)
	if err == nil {
		a.recordCLISyncFingerprintUnsafe()
	}
	a.cliSyncMu.Unlock()

	if err != nil {
		a.handleErrorLog("system", i18n.T("自動同步 PHP CLI Shim 失敗"), err)
		return
	}
	a.saveStateMu.Lock()
	enabled := a.appCfg != nil && a.appCfg.Global.CLI.Enabled
	a.saveStateMu.Unlock()
	if res != nil && res.DefaultPHP != "" && enabled {
		a.handleLog("system", i18n.Tfmt("  ✓ PHP CLI Shim 已同步 (預設: PHP %s -> %s)", res.DefaultPHP, res.DefaultVersion))
	}
	a.emitCLIStatusChanged(res, enabled)
}

// syncCLIShimsInternal 執行一次 CLI Shim 同步，並在必要時把 .active_php 或回退預設值同步回 wincmp.json
func (a *App) syncCLIShimsInternal(preferActiveFile bool) (*cli.SyncResult, error) {
	scanRes, err := a.ensureScanResult()
	if err != nil {
		return nil, err
	}

	a.saveStateMu.Lock()
	if a.appCfg == nil {
		a.saveStateMu.Unlock()
		return &cli.SyncResult{ShimDir: cli.ShimDir(a.baseDir)}, nil
	}
	cliCfg := a.appCfg.Global.CLI.Clone()
	a.saveStateMu.Unlock()

	configDirty := false

	// 雙向同步：若使用者於終端機執行過 wincmp-php use，優先將 .active_php 同步回設定檔
	if preferActiveFile && cliCfg.Enabled {
		if activeFromTerminal := cli.ReadActivePHP(a.baseDir); activeFromTerminal != "" && activeFromTerminal != cliCfg.DefaultPHP {
			if hasInstalledPHPBranch(scanRes, activeFromTerminal) {
				cliCfg.DefaultPHP = activeFromTerminal
				configDirty = true
			}
		}
	}

	syncRes, err := cli.SyncShims(a.baseDir, scanRes, &cliCfg)
	if err != nil {
		return nil, err
	}

	// 若預設分支原本為空或已卸載而自動回退至其他版本，同步回寫設定檔
	if cliCfg.Enabled && syncRes.DefaultPHP != cliCfg.DefaultPHP {
		cliCfg.DefaultPHP = syncRes.DefaultPHP
		configDirty = true
	}

	if configDirty && !a.captureReadOnly {
		a.saveStateMu.Lock()
		a.appCfg.Global.CLI = cliCfg.Clone()
		cfgPath := filepath.Join(a.baseDir, "conf", "wincmp.json")
		_ = a.appCfg.Save(cfgPath)
		a.saveStateMu.Unlock()
	}

	return syncRes, nil
}

func hasInstalledPHPBranch(scanRes *scanner.ScanResult, branch string) bool {
	if scanRes == nil || branch == "" {
		return false
	}
	for _, p := range scanRes.PHPList {
		if p.MajorMin == branch {
			phpExe := filepath.Join(filepath.Dir(p.ExePath), "php.exe")
			if info, err := os.Stat(phpExe); err == nil && !info.IsDir() {
				return true
			}
		}
	}
	return false
}

// buildCLIStatusSnapshot 組合完整的 CLI 狀態快照供前端渲染
func (a *App) buildCLIStatusSnapshot(preferActiveFile bool) (*CLIStatusSnapshot, error) {
	var syncRes *cli.SyncResult
	var err error

	if a.captureReadOnly {
		scanRes, _ := a.ensureScanResult()
		var cliCfg config.CLISettings
		if a.appCfg != nil {
			cliCfg = a.appCfg.Global.CLI.Clone()
		} else {
			cliCfg = config.DefaultCLISettings()
		}
		branches := cli.CollectPHPBranches(a.baseDir, scanRes)
		syncRes = &cli.SyncResult{
			ShimDir:    cli.ShimDir(a.baseDir),
			DefaultPHP: cliCfg.DefaultPHP,
			Branches:   branches,
		}
	} else {
		syncRes, err = a.syncCLIShimsInternal(preferActiveFile)
		if err != nil {
			return nil, err
		}
	}

	a.saveStateMu.Lock()
	var cliCfg config.CLISettings
	if a.appCfg != nil {
		cliCfg = a.appCfg.Global.CLI.Clone()
	} else {
		cliCfg = config.DefaultCLISettings()
	}
	a.saveStateMu.Unlock()

	integrations := cli.ListIntegrations(a.baseDir, cliCfg.CustomIDESettings)
	diagnosis := cli.DiagnoseEnvironment(a.baseDir)

	return &CLIStatusSnapshot{
		Settings:     cliCfg,
		Sync:         *syncRes,
		Integrations: integrations,
		Diagnosis:    diagnosis,
	}, nil
}

// GetCLIStatus 取得最新 PHP CLI Shim 狀態、別名清單、外部整合狀態與環境衝突診斷
// 若偵測到手動增刪 PHP/Composer 或編輯 php.ini，先自動失效快取並重建 Shim
func (a *App) GetCLIStatus() (*CLIStatusSnapshot, error) {
	if !a.captureReadOnly {
		a.checkAndAutoSyncCLI()
	}
	return a.buildCLIStatusSnapshot(true)
}

// SyncCLIShims 手動強制重新掃描並同步 bin/cli 下所有受管 Shim
func (a *App) SyncCLIShims() (*CLIStatusSnapshot, error) {
	a.cliSyncMu.Lock()
	if !a.captureReadOnly {
		scanner.InvalidateScanCache()
		if res, err := scanner.ScanBinDir(a.baseDir); err == nil {
			a.scanMu.Lock()
			a.scanRes = res
			a.scanMu.Unlock()
		}
	}
	snap, err := a.buildCLIStatusSnapshot(false)
	if err == nil && !a.captureReadOnly {
		a.recordCLISyncFingerprintUnsafe()
	}
	a.cliSyncMu.Unlock()
	if err != nil {
		return nil, err
	}
	a.handleLog("system", i18n.Tfmt("已手動同步 PHP CLI Shim (%s)", snap.Sync.ShimDir))
	a.emitCLIStatusChanged(&snap.Sync, snap.Settings.Enabled)
	return snap, nil
}

// SetDefaultCLIPHP 切換預設 PHP CLI 分支（如 "8.2", "8.5"），即時更新 .active_php 與設定檔
func (a *App) SetDefaultCLIPHP(majorMin string) (*CLIStatusSnapshot, error) {
	if a.captureReadOnly {
		return a.buildCLIStatusSnapshot(false)
	}

	branch := cli.NormalizeBranch(majorMin)
	if branch == "" {
		return nil, fmt.Errorf("%s: %s", i18n.T("無效的 PHP 版本分支"), majorMin)
	}

	scanRes, err := a.ensureScanResult()
	if err != nil {
		return nil, err
	}
	if !hasInstalledPHPBranch(scanRes, branch) {
		return nil, fmt.Errorf("%s", i18n.Tfmt("尚未安裝 PHP %s，無法設為預設 CLI 版本", branch))
	}

	a.saveStateMu.Lock()
	a.appCfg.Global.CLI.Enabled = true
	a.appCfg.Global.CLI.DefaultPHP = branch
	cfgPath := filepath.Join(a.baseDir, "conf", "wincmp.json")
	saveErr := a.appCfg.Save(cfgPath)
	a.saveStateMu.Unlock()
	if saveErr != nil {
		return nil, fmt.Errorf(i18n.T("無法儲存設定檔: %w"), saveErr)
	}

	a.cliSyncMu.Lock()
	snap, err := a.buildCLIStatusSnapshot(false)
	if err == nil {
		a.recordCLISyncFingerprintUnsafe()
	}
	a.cliSyncMu.Unlock()
	if err != nil {
		return nil, err
	}
	a.handleLog("system", i18n.Tfmt("已將預設 PHP CLI 切換為 PHP %s (%s)", snap.Sync.DefaultPHP, snap.Sync.DefaultVersion))
	a.emitCLIStatusChanged(&snap.Sync, snap.Settings.Enabled)
	return snap, nil
}

// SaveCLISettings 驗證並儲存 PHP CLI 設定（含自訂別名、Composer 開關等），同時重建 Shim
func (a *App) SaveCLISettings(newSettings config.CLISettings) (*CLIStatusSnapshot, error) {
	if a.captureReadOnly {
		return a.buildCLIStatusSnapshot(false)
	}

	scanRes, err := a.ensureScanResult()
	if err != nil {
		return nil, err
	}

	// 正規化預設分支
	if strings.TrimSpace(newSettings.DefaultPHP) != "" {
		norm := cli.NormalizeBranch(newSettings.DefaultPHP)
		if norm == "" {
			return nil, fmt.Errorf("%s: %s", i18n.T("無效的 PHP 版本分支"), newSettings.DefaultPHP)
		}
		newSettings.DefaultPHP = norm
	}

	// 嚴格驗證所有自訂別名名稱與目標分支
	cleanedAliases := make(map[string]string, len(newSettings.CustomAliases))
	seenLower := make(map[string]bool)
	for rawName, rawBranch := range newSettings.CustomAliases {
		name := strings.TrimSpace(rawName)
		if err := cli.ValidateAliasName(name); err != nil {
			return nil, err
		}
		lower := strings.ToLower(name)
		if seenLower[lower] {
			return nil, fmt.Errorf("%s", i18n.Tfmt("別名 '%s' 重複定義", name))
		}
		// 若開啟自動分支別名，避免與自動產生的 phpXX 同名混淆
		if newSettings.AutoBranchAlias {
			for _, p := range scanRes.PHPList {
				if strings.EqualFold(cli.BranchAliasName(p.MajorMin), name) {
					return nil, fmt.Errorf("%s", i18n.Tfmt("別名 '%s' 與系統自動產生的分支別名重複", name))
				}
			}
		}
		branch := cli.NormalizeBranch(rawBranch)
		if branch == "" || !hasInstalledPHPBranch(scanRes, branch) {
			// 停用 CLI 時寬容略過已卸載分支的舊別名，避免阻擋使用者一鍵停止 CLI
			if !newSettings.Enabled {
				continue
			}
			return nil, fmt.Errorf("%s", i18n.Tfmt("別名 '%s' 指定的 PHP 分支 '%s' 尚未安裝", name, rawBranch))
		}
		seenLower[lower] = true
		cleanedAliases[name] = branch
	}
	newSettings.CustomAliases = cleanedAliases

	// 驗證自訂 IDE 路徑清單
	cleanedCustomIDEs := make([]string, 0, len(newSettings.CustomIDESettings))
	seenIDEs := make(map[string]bool)
	for _, p := range newSettings.CustomIDESettings {
		validPath, err := cli.ValidateCustomIDESettingsPath(p)
		if err != nil {
			continue
		}
		lower := strings.ToLower(validPath)
		if !seenIDEs[lower] {
			seenIDEs[lower] = true
			cleanedCustomIDEs = append(cleanedCustomIDEs, validPath)
		}
	}
	newSettings.CustomIDESettings = cleanedCustomIDEs

	a.saveStateMu.Lock()
	a.appCfg.Global.CLI = newSettings.Clone()
	cfgPath := filepath.Join(a.baseDir, "conf", "wincmp.json")
	saveErr := a.appCfg.Save(cfgPath)
	a.saveStateMu.Unlock()
	if saveErr != nil {
		return nil, fmt.Errorf(i18n.T("無法儲存設定檔: %w"), saveErr)
	}

	a.cliSyncMu.Lock()
	snap, err := a.buildCLIStatusSnapshot(false)
	if err == nil {
		a.recordCLISyncFingerprintUnsafe()
	}
	a.cliSyncMu.Unlock()
	if err != nil {
		return nil, err
	}
	a.handleLog("system", i18n.T("已更新 PHP CLI 設定並完成 Shim 同步"))
	a.emitCLIStatusChanged(&snap.Sync, snap.Settings.Enabled)
	return snap, nil
}

// ApplyCLIIntegration 對指定 IDE、Shell Profile 或使用者 PATH 一鍵套用（或更新）WinCMP CLI 路徑
func (a *App) ApplyCLIIntegration(integrationID string) (*CLIStatusSnapshot, error) {
	if a.captureReadOnly {
		return a.buildCLIStatusSnapshot(false)
	}

	// 套用外部整合前先確保 bin/cli Shim 已啟用並同步存在
	if _, err := a.syncCLIShimsInternal(true); err != nil {
		return nil, err
	}

	a.saveStateMu.Lock()
	customIDEs := append([]string(nil), a.appCfg.Global.CLI.CustomIDESettings...)
	a.saveStateMu.Unlock()

	if err := cli.ApplyIntegration(a.baseDir, integrationID, customIDEs); err != nil {
		a.handleErrorLog("system", i18n.Tfmt("套用 CLI 整合失敗 (%s)", integrationID), err)
		return nil, err
	}
	a.handleLog("system", i18n.Tfmt("已成功套用 CLI 整合：%s", integrationID))
	return a.buildCLIStatusSnapshot(false)
}

// RemoveCLIIntegration 從指定 IDE、Shell Profile 或使用者 PATH 乾淨移除 WinCMP CLI 路徑
func (a *App) RemoveCLIIntegration(integrationID string) (*CLIStatusSnapshot, error) {
	if a.captureReadOnly {
		return a.buildCLIStatusSnapshot(false)
	}

	a.saveStateMu.Lock()
	customIDEs := append([]string(nil), a.appCfg.Global.CLI.CustomIDESettings...)
	a.saveStateMu.Unlock()

	if err := cli.RemoveIntegration(a.baseDir, integrationID, customIDEs); err != nil {
		a.handleErrorLog("system", i18n.Tfmt("移除 CLI 整合失敗 (%s)", integrationID), err)
		return nil, err
	}
	a.handleLog("system", i18n.Tfmt("已成功移除 CLI 整合：%s", integrationID))
	return a.buildCLIStatusSnapshot(false)
}

// AddCustomIDESettings 彈出系統檔案選擇器，讓使用者手動加入自訂 VS Code 系 IDE 的 settings.json
func (a *App) AddCustomIDESettings() (*CLIStatusSnapshot, error) {
	if a.captureReadOnly {
		return a.buildCLIStatusSnapshot(false)
	}
	if a.wailsApp == nil {
		return nil, fmt.Errorf("%s", i18n.T("應用程式 Context 未初始化"))
	}

	selected, err := a.wailsApp.Dialog.OpenFile().
		SetTitle(i18n.T("選擇 IDE settings.json 檔案")).
		CanChooseFiles(true).
		CanChooseDirectories(false).
		AddFilter("JSON Files (*.json)", "*.json").
		PromptForSingleSelection()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(selected) == "" {
		return a.buildCLIStatusSnapshot(false)
	}

	validPath, err := cli.ValidateCustomIDESettingsPath(selected)
	if err != nil {
		return nil, err
	}

	// 檢查是否與內建自動偵測 IDE 清單重複，避免默默寫入設定卻在清單被去重而讓使用者困惑
	for _, item := range cli.ListIntegrations(a.baseDir, nil) {
		if item.Category == "ide" && strings.EqualFold(filepath.Clean(item.TargetPath), validPath) {
			return nil, fmt.Errorf("%s", i18n.Tfmt("此設定檔已存在於內建 IDE 清單 (%s)，請直接於 IDE 分類中操作", item.Name))
		}
	}

	a.saveStateMu.Lock()
	exists := false
	for _, existing := range a.appCfg.Global.CLI.CustomIDESettings {
		if strings.EqualFold(filepath.Clean(existing), validPath) {
			exists = true
			break
		}
	}
	if exists {
		a.saveStateMu.Unlock()
		return nil, fmt.Errorf("%s", i18n.T("此自訂 IDE 設定檔已在清單中"))
	}
	a.appCfg.Global.CLI.CustomIDESettings = append(a.appCfg.Global.CLI.CustomIDESettings, validPath)
	cfgPath := filepath.Join(a.baseDir, "conf", "wincmp.json")
	if saveErr := a.appCfg.Save(cfgPath); saveErr != nil {
		a.saveStateMu.Unlock()
		return nil, fmt.Errorf(i18n.T("無法儲存設定檔: %w"), saveErr)
	}
	a.saveStateMu.Unlock()

	return a.buildCLIStatusSnapshot(false)
}

// RemoveCustomIDESettings 從自訂清單移除指定的 IDE settings.json 路徑（保留檔案本身不動）
func (a *App) RemoveCustomIDESettings(settingsPath string) (*CLIStatusSnapshot, error) {
	if a.captureReadOnly {
		return a.buildCLIStatusSnapshot(false)
	}
	target := filepath.Clean(strings.TrimSpace(settingsPath))

	a.saveStateMu.Lock()
	next := make([]string, 0, len(a.appCfg.Global.CLI.CustomIDESettings))
	for _, p := range a.appCfg.Global.CLI.CustomIDESettings {
		if !strings.EqualFold(filepath.Clean(p), target) {
			next = append(next, p)
		}
	}
	a.appCfg.Global.CLI.CustomIDESettings = next
	cfgPath := filepath.Join(a.baseDir, "conf", "wincmp.json")
	saveErr := a.appCfg.Save(cfgPath)
	a.saveStateMu.Unlock()
	if saveErr != nil {
		return nil, fmt.Errorf(i18n.T("無法儲存設定檔: %w"), saveErr)
	}

	return a.buildCLIStatusSnapshot(false)
}

// OpenCLIShimDir 在系統檔案總管中開啟 <WinCMP>/bin/cli 目錄
func (a *App) OpenCLIShimDir() error {
	dir := cli.ShimDir(a.baseDir)
	_ = os.MkdirAll(dir, 0755)
	return a.OpenFolder(dir)
}
