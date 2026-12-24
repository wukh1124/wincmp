package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	mysql "github.com/go-sql-driver/mysql"
	"golang.org/x/sys/windows"

	"wincmp/internal/config"
	"wincmp/internal/detect"
	"wincmp/internal/hosts"
	"wincmp/internal/i18n"
	"wincmp/internal/preset"
	"wincmp/internal/process"
	"wincmp/internal/redisexplorer"
	"wincmp/internal/resource"
	"wincmp/internal/scanner"
	"wincmp/internal/singleinstance"
	"wincmp/internal/terminal"
	"wincmp/internal/updater"
)

// ==========================================
// 1. 設定與服務掃描 API
// ==========================================

// GetDetailedResources 獲取詳細的 CPU & RAM 監控數據（優先複用新鮮快照）
func (a *App) GetDetailedResources() (resource.DetailedResources, error) {
	if a.resMonitor == nil {
		return resource.DetailedResources{}, fmt.Errorf("%s", i18n.T("資源監控器未初始化"))
	}
	return a.resMonitor.GetDetailedResourceUsage()
}

// RefreshDetailedResources 強制穿透快取重新計算詳細的 CPU & RAM 監控數據（含後端冷卻節流）
func (a *App) RefreshDetailedResources() (resource.DetailedResources, error) {
	if a.resMonitor == nil {
		return resource.DetailedResources{}, fmt.Errorf("%s", i18n.T("資源監控器未初始化"))
	}
	return a.resMonitor.GetDetailedResourceUsageOpt(true)
}

// CheckPortConflicts 檢查核心服務端口是否被佔用
func (a *App) CheckPortConflicts() (map[string]bool, error) {
	var ports []int

	// MariaDB Port
	dbPort := a.appCfg.Global.MariaDBPort
	if dbPort <= 0 {
		dbPort = 3306
	}
	ports = append(ports, dbPort)

	// Mailpit Ports
	smtpPort := a.appCfg.Global.MailpitSMTPPort
	if smtpPort <= 0 {
		smtpPort = 1025
	}
	httpPort := a.appCfg.Global.MailpitHTTPPort
	if httpPort <= 0 {
		httpPort = 8025
	}
	ports = append(ports, smtpPort, httpPort)

	conflicts := make(map[string]bool)
	for _, p := range ports {
		isRunning := false
		if p == dbPort {
			isRunning = a.IsMariaDBRunning()
		} else if p == smtpPort || p == httpPort {
			isRunning = a.procMgr.IsRunning("mailpit")
		}

		// 只有當服務未運行且端口不可用時，才視為衝突
		if !isRunning && !process.IsPortAvailable(p) {
			conflicts[strconv.Itoa(p)] = true
		} else {
			conflicts[strconv.Itoa(p)] = false
		}
	}

	return conflicts, nil
}

// GetConfig 獲取當前記憶體中的全域設定檔
func (a *App) GetConfig() *config.WincmpConfig {
	if !a.captureReadOnly || a.appCfg == nil {
		return a.appCfg
	}
	// 截圖唯讀模式：回傳記憶體副本並強制套用截圖偏好（不改寫 a.appCfg 與磁碟檔案）
	cloned := *a.appCfg
	cloned.Global.LastServiceState = a.appCfg.Global.LastServiceState.Clone()
	cloned.Global.WincmpOnboardingShown = true
	cloned.Global.WincmpDepOnboardingShown = true
	cloned.Global.WincmpSidebarGuideShown = true
	cloned.Global.FontSize = "small"
	cloned.Global.Language = "en-US"
	return &cloned
}

// SaveConfig 將新的設定檔寫入記憶體並持久化保存到 conf/wincmp.json
func (a *App) SaveConfig(newCfg *config.WincmpConfig) error {
	if a.captureReadOnly {
		return nil
	}
	if newCfg == nil {
		return fmt.Errorf("%s", i18n.T("設定檔為空，無法儲存"))
	}

	// 後端安全驗證：檢查專案名稱與網域格式是否合規
	projectNamePattern := regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	for _, proj := range newCfg.Projects {
		name := strings.TrimSpace(proj.Name)
		if name == "" {
			return fmt.Errorf("%s", i18n.T("專案名稱不能為空"))
		}
		if !projectNamePattern.MatchString(name) {
			return fmt.Errorf("%s", i18n.Tfmt("專案名稱 '%s' 格式不正確。僅能包含英數字、連字號(-)與底線(_)。", name))
		}
		for _, dom := range proj.Domains {
			domTrimmed := strings.TrimSpace(dom)
			if domTrimmed == "" {
				continue
			}
			if !hosts.IsValidDomain(domTrimmed) {
				return fmt.Errorf("%s", i18n.Tfmt("網域 '%s' 格式不正確。僅能包含英數字、連字號(-)、底線(_)與點(.)，且不能包含埠號或路徑。", domTrimmed))
			}
		}
	}

	a.saveStateMu.Lock()
	// 保留後端維護的服務運行狀態、更新檢查標記與 CLI 專屬設定，防止前端持有舊設定快照時整包覆寫遺失
	if a.appCfg != nil {
		newCfg.Global.LastServiceState = a.appCfg.Global.LastServiceState.Clone()
		newCfg.Global.LastCheckUpdateTime = a.appCfg.Global.LastCheckUpdateTime
		newCfg.Global.HasUpdateAvailable = a.appCfg.Global.HasUpdateAvailable
		newCfg.Global.LatestUpdateVersion = a.appCfg.Global.LatestUpdateVersion
		newCfg.Global.CLI = a.appCfg.Global.CLI.Clone()
	}

	a.appCfg = newCfg
	cfgPath := filepath.Join(a.baseDir, "conf", "wincmp.json")

	if err := a.appCfg.Save(cfgPath); err != nil {
		a.saveStateMu.Unlock()
		return fmt.Errorf(i18n.T("無法儲存設定檔: %w"), err)
	}
	lang := a.appCfg.Global.Language
	a.saveStateMu.Unlock()

	// 更新後端語系並同步刷新系統托盤選單
	i18n.SetLanguage(lang)
	a.updateTrayMenu()

	return nil
}

// SaveQuickSettings 快速儲存主題、語言與字體大小設定，避免與其他設定頁草稿衝突
func (a *App) SaveQuickSettings(theme string, language string, fontSize string) error {
	if a.captureReadOnly {
		return nil
	}
	a.saveStateMu.Lock()
	a.appCfg.Global.Theme = theme
	a.appCfg.Global.Language = language
	a.appCfg.Global.FontSize = fontSize
	cfgPath := filepath.Join(a.baseDir, "conf", "wincmp.json")

	if err := a.appCfg.Save(cfgPath); err != nil {
		a.saveStateMu.Unlock()
		return fmt.Errorf(i18n.T("無法儲存設定檔: %w"), err)
	}
	a.saveStateMu.Unlock()

	// 更新後端語系並同步刷新系統托盤選單
	i18n.SetLanguage(language)
	a.updateTrayMenu()

	return nil
}

// ScanServices 重新掃描 bin/ 目錄並更新二進位服務版本資訊
// ScanServices 執行一次服務掃描並更新快取
// 顯式呼叫時先清除掃描快取，確保手動安裝/替換的依賴（如 php_redis）能立即反映
func (a *App) ScanServices() (*scanner.ScanResult, error) {
	scanner.InvalidateScanCache()
	res, err := scanner.ScanBinDir(a.baseDir)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("服務掃描失敗: %w"), err)
	}
	a.scanMu.Lock()
	a.scanRes = res
	a.scanMu.Unlock()
	a.syncCLIShimsOnScan()
	return res, nil
}

// GetScanResult 獲取當前已快取的服務掃描結果
func (a *App) GetScanResult() *scanner.ScanResult {
	res, err := a.ensureScanResult()
	if err != nil {
		return nil
	}
	return res
}

// ServicesStateSnapshot 封裝服務運行狀態與自動恢復進度，供前端單次原子讀取與事件推送
type ServicesStateSnapshot struct {
	Statuses       map[string]bool `json:"statuses"`
	Restoring      map[string]bool `json:"restoring"`
	RestorePending bool            `json:"restore_pending"`
}

// EnablePHPRedisExtension 自動平滑啟用 conf/php/php.ini 中的 extension=redis
func (a *App) EnablePHPRedisExtension() error {
	if err := config.EnsurePHPIniRedisExtension(a.baseDir); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("啟用 Redis 擴充失敗"), err)
	}
	scanner.InvalidateScanCache()
	// 同步刷新 CLI .runtime/php.ini 讓終端 PHP 立即載入 Redis 擴充
	a.syncCLIShimsOnScan()
	return nil
}

// IsServiceRunning 檢查特定服務是否正在運行
func (a *App) IsServiceRunning(serviceKey string) bool {
	if a.procMgr == nil {
		return false
	}
	return a.procMgr.IsRunning(serviceKey)
}

// GetServicesStatus 獲取所有已偵測服務的運行狀態對照表
func (a *App) GetServicesStatus() map[string]bool {
	status := make(map[string]bool)
	a.scanMu.Lock()
	scanRes := a.scanRes
	a.scanMu.Unlock()

	if a.procMgr == nil || scanRes == nil {
		return status
	}

	// Caddy
	status["caddy"] = a.procMgr.IsRunning("caddy")

	// Mailpit
	status["mailpit"] = a.procMgr.IsRunning(process.MailpitServiceKey())

	// Redis
	status["redis"] = a.procMgr.IsRunning(process.RedisServiceKey())

	// MariaDB
	for _, m := range scanRes.MariaDBList {
		key := process.MariaDBServiceKey(m.Version)
		status[key] = a.procMgr.IsRunning(key)
	}

	// PHP
	for _, p := range scanRes.PHPList {
		key := process.PHPServiceKey(p.Version)
		status[key] = a.procMgr.IsRunning(key)
	}

	// 專案 Runtime 狀態
	if a.appCfg != nil {
		for _, proj := range a.appCfg.Projects {
			if proj.Enabled && preset.IsRuntimeProject(proj.Type) {
				key := process.RuntimeServiceKey(proj.Name)
				status[key] = a.procMgr.IsRunning(key)
			}
		}
	}

	return status
}

// GetServicesStateSnapshot 獲取服務運行狀態與自動恢復中狀態快照
func (a *App) GetServicesStateSnapshot() ServicesStateSnapshot {
	statuses := a.GetServicesStatus()

	a.restoringMu.RLock()
	restoring := make(map[string]bool, len(a.restoringServices))
	for k, v := range a.restoringServices {
		if v {
			restoring[k] = true
		}
	}
	pending := a.restorePending
	a.restoringMu.RUnlock()

	return ServicesStateSnapshot{
		Statuses:       statuses,
		Restoring:      restoring,
		RestorePending: pending,
	}
}

// emitServicesStatusChanged 向前端推送最新的服務狀態與自動恢復進度快照
func (a *App) emitServicesStatusChanged() {
	a.emitEvent("services_status_changed", a.GetServicesStateSnapshot())
}

// ==========================================
// 2. 服務控制 API (Caddy, MariaDB, PHP, Mailpit)
// ==========================================

// StartCaddy 啟動 Caddy 反向代理服務
func (a *App) StartCaddy(version string, exePath string) error {
	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}

	// 1. 檢查並更新憑證
	a.checkSSLCerts()

	// 2. 生成 Caddy 配置文件
	if err := a.generateCaddyfiles(); err != nil {
		return fmt.Errorf(i18n.T("產生 Caddy 配置文件失敗: %w"), err)
	}

	// 3. 啟動進程
	if err := a.procMgr.StartCaddy(version, exePath); err != nil {
		return fmt.Errorf(i18n.T("啟動 Caddy 失敗: %w"), err)
	}

	// 4. 自動更新 Hosts 檔案
	a.triggerHostsUpdate()

	a.saveLastServiceState()

	return nil
}

// StopCaddy 停止 Caddy 服務
func (a *App) StopCaddy() error {
	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}
	a.procMgr.StopCaddy()
	a.saveLastServiceState()
	return nil
}

// ReloadCaddy 重新載入 Caddy 設定檔，並觸發 Hosts 檔案檢查
func (a *App) ReloadCaddy() error {
	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}
	if err := a.regenerateCaddyAndReload(); err != nil {
		return fmt.Errorf(i18n.T("重新載入 Caddy 失敗: %w"), err)
	}
	return nil
}

// StartMariaDB 啟動 MariaDB 資料庫服務 (同步等待啟動完成)
func (a *App) StartMariaDB(version string) error {
	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}

	// 異步啟動
	done, errCh := a.procMgr.StartMariaDBAsync(
		version,
		a.appCfg.Global.MariaDBExternal,
		a.appCfg.Global.MariaDBBasedir,
		a.appCfg.Global.MariaDBDatadir,
		a.appCfg.Global.MariaDBType,
		a.appCfg.Global.MariaDBPort,
	)

	// 等待 Go routine 完成並回傳錯誤狀態
	<-done
	if err := <-errCh; err != nil {
		return fmt.Errorf(i18n.T("啟動 MariaDB 失敗: %w"), err)
	}

	a.saveLastServiceState()

	return nil
}

// StopMariaDB 停止 MariaDB 服務
func (a *App) StopMariaDB(version string) error {
	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}

	portVal := a.appCfg.Global.MariaDBPort
	if portVal <= 0 {
		portVal = 3306
	}

	err := a.procMgr.StopMariaDB(
		version,
		a.appCfg.Global.MariaDBExternal,
		a.appCfg.Global.MariaDBBasedir,
		a.appCfg.Global.MariaDBType,
		portVal,
	)
	if err != nil {
		return fmt.Errorf(i18n.T("停止 MariaDB 失敗: %w"), err)
	}

	a.saveLastServiceState()

	return nil
}

// StartMailpit 啟動 Mailpit 郵件測試服務
func (a *App) StartMailpit(version string, exePath string, smtpPort int, httpPort int, useDB bool) error {
	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}
	if err := a.procMgr.StartMailpit(version, exePath, smtpPort, httpPort, useDB); err != nil {
		return fmt.Errorf(i18n.T("啟動 Mailpit 失敗: %w"), err)
	}

	a.saveLastServiceState()

	return nil
}

// StopMailpit 停止 Mailpit 服務
func (a *App) StopMailpit() error {
	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}
	a.procMgr.StopMailpit()
	a.saveLastServiceState()
	return nil
}

// StartRedis 啟動 Redis 快取服務
func (a *App) StartRedis(version string, exePath string, port int) error {
	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}
	if port <= 0 {
		port = a.redisPort()
	}
	if err := a.procMgr.StartRedis(version, exePath, port); err != nil {
		return fmt.Errorf(i18n.T("啟動 Redis 失敗: %w"), err)
	}
	a.saveLastServiceState()
	return nil
}

// StopRedis 停止 Redis 服務
func (a *App) StopRedis() error {
	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}
	if err := a.procMgr.StopRedis(); err != nil {
		return err
	}
	a.saveLastServiceState()
	return nil
}

// RestartRedis 重啟 Redis 服務
func (a *App) RestartRedis(version string, exePath string, port int) error {
	_ = a.StopRedis()
	time.Sleep(500 * time.Millisecond)
	return a.StartRedis(version, exePath, port)
}

// StartPHP 啟動特定版本的 PHP-CGI 多行程服務
func (a *App) StartPHP(version string) error {
	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}

	var targetPHP *scanner.PHPVersionInfo
	for i := range a.scanRes.PHPList {
		if a.scanRes.PHPList[i].Version == version {
			targetPHP = &a.scanRes.PHPList[i]
			break
		}
	}

	if targetPHP == nil {
		return fmt.Errorf(i18n.T("找不到指定版本 %s 的 PHP-CGI"), version)
	}

	// 套用進程數配置
	count := a.appCfg.Global.PHP.ProcessesPerVersion
	if c, ok := a.appCfg.Global.PHP.Processes[targetPHP.MajorMin]; ok {
		count = c
	}
	targetPHP.PortCount = count

	if err := a.procMgr.StartPHPCGI(*targetPHP); err != nil {
		return fmt.Errorf(i18n.T("啟動 PHP-CGI %s 失敗: %w"), version, err)
	}

	// StartPHPCGI 會確保 conf/ssl/cacert.pem 就緒，順帶刷新 CLI .runtime/php.ini 的 CA 絕對路徑
	a.syncCLIShimsOnScan()

	a.saveLastServiceState()

	return nil
}

// StopPHP 停止特定版本的 PHP-CGI 服務
func (a *App) StopPHP(version string) error {
	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}
	a.procMgr.StopPHPCGI(version)
	a.saveLastServiceState()
	return nil
}

// ==========================================
// 3. 專案 Runtime 啟停 API (Node/Bun/Python/Go)
// ==========================================

// StartProjectRuntime 啟動特定專案的背景/終端 Runtime
func (a *App) StartProjectRuntime(projectName string) error {
	a.startProjMu.Lock()
	defer a.startProjMu.Unlock()

	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}

	var proj *config.ProjectConfig
	for i := range a.appCfg.Projects {
		if a.appCfg.Projects[i].Name == projectName {
			proj = &a.appCfg.Projects[i]
			break
		}
	}
	if proj == nil {
		return fmt.Errorf(i18n.T("找不到專案 %s"), projectName)
	}

	// 1. 推導實際連接埠
	portVal := proj.RuntimePort
	if portVal == 0 {
		preset_ := preset.GetPreset(proj.Type)
		portVal = preset_.DefaultPort
		if portVal == 0 {
			portVal = 3000
		}
	}

	// 2. 軟體連接埠佔用檢查 (檢查是否有其他運行中的專案宣告佔用相同連接埠)
	for _, p := range a.appCfg.Projects {
		if p.Name != projectName && p.Enabled && preset.IsRuntimeProject(p.Type) {
			if a.procMgr.IsRunning(process.RuntimeServiceKey(p.Name)) {
				pPort := p.RuntimePort
				if pPort == 0 {
					pPreset := preset.GetPreset(p.Type)
					pPort = pPreset.DefaultPort
					if pPort == 0 {
						pPort = 3000
					}
				}
				if pPort == portVal {
					return fmt.Errorf("%s", i18n.Tfmt("端口 %d 已被專案 '%s' 佔用中（運行中）", portVal, p.Name))
				}
			}
		}
	}

	// 3. 實體端口佔用檢查
	if !process.IsPortAvailable(portVal) {
		return fmt.Errorf(i18n.T("端口 %d 已被其他進程佔用"), portVal)
	}

	// 2. 推導執行路徑 (Bundled Runtime 優先，否則尋找系統 PATH)
	exePath := ""
	resolvedRT := proj.RuntimeType
	hasNode := len(a.scanRes.NodeList) > 0
	hasBun := len(a.scanRes.BunList) > 0
	if resolvedRT == "auto" {
		if proj.UseWinCMPBin {
			if hasNode {
				resolvedRT = "node"
			} else if hasBun {
				resolvedRT = "bun"
			} else {
				return fmt.Errorf("%s", i18n.T("本機或內建環境中未偵測到 Node.js 或 Bun，請先下載並安裝 Node.js 運行環境"))
			}
		} else {
			if _, err := exec.LookPath("node"); err == nil {
				resolvedRT = "node"
			} else if _, err := exec.LookPath("bun"); err == nil {
				resolvedRT = "bun"
			} else {
				return fmt.Errorf("%s", i18n.T("系統環境中未偵測到 Node.js 或 Bun，請先安裝 Node.js 運行環境"))
			}
		}
	}

	if resolvedRT == "custom" {
		// 為了讓自訂指令也能使用內建的 php/node/bun
		if proj.UseWinCMPBin {
			if proj.Type == preset.TypeLaravelWebSocket {
				phpVer := proj.PHPVersion
				if phpVer == "" {
					phpVer = proj.RuntimeVersion
				}
				exePath = a.resolveBundledPHPExe(phpVer)
			}
			if exePath == "" && hasNode {
				for _, n := range a.scanRes.NodeList {
					if n.Version == proj.RuntimeVersion {
						exePath = n.ExePath
						break
					}
				}
				if exePath == "" && len(a.scanRes.NodeList) > 0 {
					exePath = a.scanRes.NodeList[0].ExePath
				}
			} else if exePath == "" && hasBun {
				for _, b := range a.scanRes.BunList {
					if b.Version == proj.RuntimeVersion {
						exePath = b.ExePath
						break
					}
				}
				if exePath == "" && len(a.scanRes.BunList) > 0 {
					exePath = a.scanRes.BunList[0].ExePath
				}
			}
		}
	}

	if proj.UseWinCMPBin {
		if resolvedRT == "php" {
			phpVer := proj.PHPVersion
			if phpVer == "" {
				phpVer = proj.RuntimeVersion
			}
			exePath = a.resolveBundledPHPExe(phpVer)
		} else if resolvedRT == "node" {
			for _, n := range a.scanRes.NodeList {
				if n.Version == proj.RuntimeVersion {
					exePath = n.ExePath
					break
				}
			}
		} else if resolvedRT == "bun" {
			for _, b := range a.scanRes.BunList {
				if b.Version == proj.RuntimeVersion {
					exePath = b.ExePath
					break
				}
			}
		}
	} else {
		// 使用系統環境變數中的執行檔
		switch resolvedRT {
		case "php":
			exePath = "php"
		case "node":
			exePath = "npm"
		case "bun":
			exePath = "bun"
		case "python":
			exePath = "python"
		case "go_air":
			exePath = "air"
		case "go_run":
			exePath = "go"
		}
	}

	if exePath == "" && resolvedRT != "custom" {
		return fmt.Errorf(i18n.T("找不到可用的 %s 執行器，請檢查設定與 PATH"), resolvedRT)
	}

	// 3. 呼叫底層 process 啟動
	if err := a.procMgr.StartRuntime(*proj, proj.RuntimeMode, exePath); err != nil {
		return fmt.Errorf(i18n.T("啟動專案 Runtime 失敗: %w"), err)
	}

	return nil
}

// resolveBundledPHPExe 從掃描結果解析指定版本的內建 php.exe 路徑
func (a *App) resolveBundledPHPExe(version string) string {
	if len(a.scanRes.PHPList) == 0 {
		return ""
	}
	var matchedExe string
	for _, p := range a.scanRes.PHPList {
		if version != "" && (p.Version == version || p.MajorMin == version) {
			matchedExe = filepath.Join(filepath.Dir(p.ExePath), "php.exe")
			break
		}
	}
	if matchedExe == "" && version == "" {
		matchedExe = filepath.Join(filepath.Dir(a.scanRes.PHPList[0].ExePath), "php.exe")
	}
	if matchedExe == "" {
		return ""
	}
	if info, err := os.Stat(matchedExe); err == nil && !info.IsDir() {
		return matchedExe
	}
	return ""
}

// StopProjectRuntime 停止特定專案的 Runtime 服務
func (a *App) StopProjectRuntime(projectName string) error {
	a.startProjMu.Lock()
	defer a.startProjMu.Unlock()

	if a.procMgr == nil {
		return fmt.Errorf("%s", i18n.T("進程管理器未初始化"))
	}

	var proj *config.ProjectConfig
	for i := range a.appCfg.Projects {
		if a.appCfg.Projects[i].Name == projectName {
			proj = &a.appCfg.Projects[i]
			break
		}
	}
	if proj == nil {
		return fmt.Errorf(i18n.T("找不到專案 %s"), projectName)
	}

	a.procMgr.StopRuntime(*proj)
	return nil
}

// ==========================================
// 4. 內建輔助方法 (Caddyfile 產生器與 SSL 檢查)
// ==========================================

// checkSSLCerts 檢查所有專案中的 SSL 憑證是否存在
func (a *App) checkSSLCerts() {
	for _, proj := range a.appCfg.Projects {
		if !proj.Enabled || !proj.UseSSL {
			continue
		}
		crt := a.appCfg.GetSSLCertPath(proj, a.baseDir)
		key := a.appCfg.GetSSLKeyPath(proj, a.baseDir)
		if crt != "" && key != "" {
			if _, err := os.Stat(crt); os.IsNotExist(err) {
				fmt.Printf("⚠️ 專案 %s: 憑證遺失，將使用自動 TLS\n", proj.Name)
			} else if _, err := os.Stat(key); os.IsNotExist(err) {
				fmt.Printf("⚠️ 專案 %s: 金鑰遺失，將使用自動 TLS\n", proj.Name)
			}
		}
	}
}

// generatePHPUpstream 產生 PHP 負載平衡設定檔
func (a *App) generatePHPUpstream() error {
	snippetDir := filepath.Join(a.baseDir, "conf", "snippets")
	os.MkdirAll(snippetDir, 0700)
	upstreamPath := filepath.Join(snippetDir, "php-upstream.caddy")

	var content strings.Builder
	for _, info := range a.scanRes.PHPList {
		count := a.appCfg.Global.PHP.ProcessesPerVersion
		if c, ok := a.appCfg.Global.PHP.Processes[info.MajorMin]; ok {
			count = c
		}
		info.PortCount = count

		phpID := strings.ReplaceAll(info.MajorMin, ".", "")
		content.WriteString(fmt.Sprintf("(php%s) {\n", phpID))
		content.WriteString("\tphp_fastcgi")
		ports := info.GetPHPPorts()
		for _, port := range ports {
			content.WriteString(fmt.Sprintf(" 127.0.0.1:%d", port))
		}
		content.WriteString("\n}\n")
	}

	return os.WriteFile(upstreamPath, []byte(content.String()), 0600)
}

// generateCaddyfiles 產生所有子專案的 .caddy 設定檔
func (a *App) generateCaddyfiles() error {
	if err := a.generatePHPUpstream(); err != nil {
		return err
	}

	sitesDir := filepath.Join(a.baseDir, "conf", "sites")
	os.MkdirAll(sitesDir, 0700)

	// 清除舊的 .caddy 檔
	if oldFiles, err := filepath.Glob(filepath.Join(sitesDir, "*.caddy")); err == nil {
		for _, f := range oldFiles {
			os.Remove(f)
		}
	}

	for _, proj := range a.appCfg.Projects {
		if !proj.Enabled {
			continue
		}

		caddyPath := filepath.Join(sitesDir, proj.Name+".caddy")
		content, err := a.buildCaddyfileContent(proj)
		if err != nil {
			return err
		}

		if err := os.WriteFile(caddyPath, []byte(content), 0600); err != nil {
			return fmt.Errorf(i18n.T("寫入 Caddy 設定檔 %s 失敗: %w"), caddyPath, err)
		}
	}
	return nil
}

// validateCaddyPath 驗證路徑安全性
func (a *App) validateCaddyPath(path string) (string, error) {
	cleaned := filepath.Clean(path)
	if strings.Contains(cleaned, "..") {
		return "", fmt.Errorf(i18n.T("路徑含非法的目錄遍歷: %s"), path)
	}
	return strings.ReplaceAll(cleaned, "\\", "/"), nil
}

// regenerateCaddyAndReload 重新產生 Caddy 設定檔，若 Caddy 運行中則自動 Reload 並更新 Hosts
func (a *App) regenerateCaddyAndReload() error {
	if err := a.generateCaddyfiles(); err != nil {
		return err
	}
	if a.procMgr.IsRunning("caddy") {
		exePath := a.procMgr.GetExePath("caddy")
		if err := a.procMgr.ReloadCaddy(exePath); err != nil {
			fmt.Printf("❌ Reload Caddy 失敗: %v\n", err)
		} else {
			fmt.Println("✅ Caddy 設定已重新載入")
		}
	}
	a.triggerHostsUpdate()
	return nil
}

// triggerHostsUpdate 檢查並更新系統 hosts 檔
func (a *App) triggerHostsUpdate() {
	if !a.appCfg.Global.AutoUpdateHosts {
		return
	}

	var allDomains []string
	for _, proj := range a.appCfg.Projects {
		if !proj.Enabled {
			continue
		}
		allDomains = append(allDomains, proj.Domains...)
	}

	if len(allDomains) == 0 {
		return
	}

	missing, err := hosts.CheckHosts(allDomains)
	if err != nil {
		a.handleErrorLog("system", i18n.T("檢查 Hosts 失敗"), err)
		return
	}

	if len(missing) == 0 {
		return
	}

	a.handleLog("system", i18n.Tfmt("🔍 偵測到 %d 個網域不在系統 Hosts 中: %s", len(missing), strings.Join(missing, ", ")))

	var invalidDomains []string
	var validMissing []string
	for _, d := range missing {
		if hosts.IsValidDomain(d) {
			validMissing = append(validMissing, d)
		} else {
			invalidDomains = append(invalidDomains, d)
		}
	}

	if len(invalidDomains) > 0 {
		a.handleLog("system", i18n.Tfmt("⚠️ 以下網域含非法字元，已跳過: %v", invalidDomains))
	}

	if len(validMissing) == 0 {
		return
	}

	// 1. 預檢 hosts 可寫入性，避免在無權限時產生無效的備份檔
	if err := hosts.CheckWritable(); err != nil {
		errMsg := i18n.T("更新系統 Hosts 失敗 (可能需要管理員權限)")
		a.handleErrorLog("system", errMsg, err)
		a.emitEvent("hosts_update_failed", fmt.Sprintf("%v", err))
		return
	}

	// 2. 備份 Hosts
	backupPath, err := hosts.BackupHosts(a.baseDir)
	if err != nil {
		a.handleErrorLog("system", i18n.T("備份 Hosts 失敗 (將停止更新)"), err)
		return
	}
	a.handleLog("system", i18n.Tfmt("✅ 已備份現有 Hosts 到: %s", backupPath))

	// 3. 更新 Hosts
	err = hosts.UpdateHosts(validMissing)
	if err != nil {
		errMsg := i18n.T("更新系統 Hosts 失敗 (可能需要管理員權限)")
		a.handleErrorLog("system", errMsg, err)

		// 既然更新失敗，且剛才已經建立了備份檔，就將其移除，避免殘留無效備份
		if errRemove := os.Remove(backupPath); errRemove != nil {
			a.handleErrorLog("system", i18n.T("移除無效備份檔失敗"), errRemove)
		} else {
			a.handleLog("system", i18n.T("已自動清除無效的 Hosts 備份檔"))
		}

		a.emitEvent("hosts_update_failed", fmt.Sprintf("%v", err))
		return
	}

	a.handleLog("system", i18n.Tfmt("🚀 已成功將 %d 個網域寫入系統 Hosts 檔", len(validMissing)))
}

// OpenFolder 用系統預設檔案瀏覽器開啟指定的本機資料夾
func (a *App) OpenFolder(path string) error {
	cleaned := strings.TrimSpace(path)
	if cleaned == "" {
		return fmt.Errorf("%s", i18n.T("路徑為空"))
	}
	absPath, err := filepath.Abs(cleaned)
	if err != nil {
		absPath = filepath.Clean(cleaned)
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return fmt.Errorf("%s: %s", i18n.T("找不到路徑"), absPath)
	}
	if !info.IsDir() {
		absPath = filepath.Dir(absPath)
	}

	verbPtr, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	dirPtr, err := windows.UTF16PtrFromString(absPath)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verbPtr, dirPtr, nil, nil, windows.SW_SHOWNORMAL)
}

// ShowInExplorer 在檔案總管中開啟所在資料夾並反白選中該檔案；若為資料夾則直接開啟
func (a *App) ShowInExplorer(path string) error {
	cleaned := strings.TrimSpace(path)
	if cleaned == "" {
		return fmt.Errorf("%s", i18n.T("路徑為空"))
	}
	absPath, err := filepath.Abs(cleaned)
	if err != nil {
		absPath = filepath.Clean(cleaned)
	}
	info, err := os.Stat(absPath)
	if err != nil {
		// 若目標檔案尚不存在，降級開啟其所在的父資料夾，避免傳入無效檔案致 Explorer 退回「文件」
		parentDir := filepath.Dir(absPath)
		if pInfo, pErr := os.Stat(parentDir); pErr == nil && pInfo.IsDir() {
			return a.OpenFolder(parentDir)
		}
		return fmt.Errorf("%s: %s", i18n.T("找不到路徑"), absPath)
	}
	if info.IsDir() {
		return a.OpenFolder(absPath)
	}

	// 檔案存在時，使用 Windows 原生 explorer.exe /select,"<絕對路徑>" 選中檔案
	// 透過 SysProcAttr.CmdLine 傳遞原始命令列，防止 Go EscapeArg 將 /select, 包裹於雙引號內導致 Explorer 退回打開文件資料夾
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: fmt.Sprintf(`explorer.exe /select,"%s"`, absPath),
	}
	return cmd.Start()
}

// openFileWithFallback 使用 Windows 原生 ShellExecute 開啟檔案（零 cmd 黑視窗），若無關聯程式則自動以記事本開啟
func openFileWithFallback(path string) error {
	cleaned := filepath.Clean(path)
	verbPtr, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	filePtr, err := windows.UTF16PtrFromString(cleaned)
	if err != nil {
		return err
	}
	err = windows.ShellExecute(0, verbPtr, filePtr, nil, nil, windows.SW_SHOWNORMAL)
	if err != nil {
		// 若系統無對應副檔名關聯或調用失敗，使用記事本作為保底開啟
		cmd := exec.Command("notepad.exe", cleaned)
		return cmd.Start()
	}
	return nil
}

// OpenPathInExplorer 用系統預設程式開啟檔案或資料夾（日誌右鍵「開啟檔案」使用）
func (a *App) OpenPathInExplorer(path string) error {
	cleaned := strings.TrimSpace(path)
	if cleaned == "" {
		return fmt.Errorf("%s", i18n.T("路徑為空"))
	}
	// 去除日誌中常見的 :line / :line:col 尾碼
	cleaned = strings.TrimRight(cleaned, `.,;`)
	if m := regexp.MustCompile(`:(\d+)(?::\d+)?$`).FindStringSubmatch(cleaned); m != nil {
		cleaned = cleaned[:len(cleaned)-len(m[0])]
	}
	cleaned = filepath.Clean(cleaned)
	info, err := os.Stat(cleaned)
	if err != nil {
		return fmt.Errorf("%s %s: %w", i18n.T("找不到路徑"), cleaned, err)
	}
	if info.IsDir() {
		return a.OpenFolder(cleaned)
	}
	return openFileWithFallback(cleaned)
}

// SelectFolder 彈出 Wails 原生的目錄選擇對話框，並回傳選擇的路徑
func (a *App) SelectFolder() (string, error) {
	if a.wailsApp == nil {
		return "", fmt.Errorf("%s", i18n.T("應用程式 Context 未初始化"))
	}
	path, err := a.wailsApp.Dialog.OpenFile().
		SetTitle(i18n.T("選擇專案目錄")).
		CanChooseDirectories(true).
		CanChooseFiles(false).
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return path, nil
}

// OpenSystemConfigFile 依類型開啟系統核心設定檔案或目錄
func (a *App) OpenSystemConfigFile(targetType string) error {
	var targetPath string
	isFolder := false

	switch targetType {
	case "hosts":
		targetPath = `C:\Windows\System32\drivers\etc\hosts`
	case "phpini":
		targetPath = filepath.Join(a.baseDir, "conf", "php", "php.ini")
	case "wincmpjson":
		targetPath = filepath.Join(a.baseDir, "conf", "wincmp.json")
	case "ssl":
		targetPath = filepath.Join(a.baseDir, "conf", "ssl")
		isFolder = true
	case "caddyfile":
		targetPath = filepath.Join(a.baseDir, "conf", "Caddyfile")
	case "caddycommon":
		targetPath = filepath.Join(a.baseDir, "conf", "snippets", "common.caddy")
	default:
		return fmt.Errorf("未知的設定檔類型: %s", targetType)
	}

	if isFolder {
		_ = os.MkdirAll(targetPath, 0755)
		return a.OpenFolder(targetPath)
	}

	// 確保檔案所在目錄存在
	if _, err := os.Stat(targetPath); os.IsNotExist(err) {
		_ = os.MkdirAll(filepath.Dir(targetPath), 0755)
		_ = os.WriteFile(targetPath, []byte("# WinCMP Configuration\n"), 0644)
	}

	return openFileWithFallback(targetPath)
}

// ==========================================
// 5. 資料庫 Explorer API
// ==========================================

// getDBPool 取得或建立 MariaDB 連線池
func (a *App) getDBPool() (*sql.DB, error) {
	portVal := a.appCfg.Global.MariaDBPort
	if portVal <= 0 {
		portVal = 3306
	}
	user := a.appCfg.Global.MariaDBUser
	if user == "" {
		user = "root"
	}
	password := a.appCfg.Global.MariaDBPassword
	cfg := mysql.NewConfig()
	cfg.User = user
	cfg.Passwd = password
	cfg.Net = "tcp"
	cfg.Addr = fmt.Sprintf("127.0.0.1:%d", portVal)
	cfg.Timeout = 5 * time.Second
	dsn := cfg.FormatDSN()

	a.dbPoolMu.Lock()
	defer a.dbPoolMu.Unlock()

	if a.dbPool != nil && a.dbPoolDSN == dsn {
		return a.dbPool, nil
	}

	if a.dbPool != nil {
		a.dbPool.Close()
	}

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(3)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(30 * time.Second)
	db.SetConnMaxIdleTime(10 * time.Second)

	a.dbPool = db
	a.dbPoolDSN = dsn
	return a.dbPool, nil
}

// IsMariaDBRunning 檢查本機 MariaDB 服務是否運行中
func (a *App) IsMariaDBRunning() bool {
	if a.appCfg.Global.MariaDBExternal {
		return a.procMgr.IsRunning(process.MariaDBExternalServiceKey)
	}
	for _, info := range a.scanRes.MariaDBList {
		if a.procMgr.IsRunning(process.MariaDBServiceKey(info.Version)) {
			return true
		}
	}
	return false
}

// QueryDatabases 查詢本機資料庫所有的 Schema 列表
func (a *App) QueryDatabases() ([]string, error) {
	db, err := a.getDBPool()
	if err != nil {
		return nil, err
	}

	rows, err := db.Query("SHOW DATABASES")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var databases = []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			databases = append(databases, name)
		}
	}
	return databases, rows.Err()
}

// QueryTables 查詢指定 Schema 的所有資料表與行數資訊
func (a *App) QueryTables(schema string) ([]string, error) {
	portVal := a.appCfg.Global.MariaDBPort
	if portVal <= 0 {
		portVal = 3306
	}
	user := a.appCfg.Global.MariaDBUser
	if user == "" {
		user = "root"
	}
	password := a.appCfg.Global.MariaDBPassword
	cfg := mysql.NewConfig()
	cfg.User = user
	cfg.Passwd = password
	cfg.Net = "tcp"
	cfg.Addr = fmt.Sprintf("127.0.0.1:%d", portVal)
	cfg.DBName = schema
	cfg.Timeout = 5 * time.Second
	dsn := cfg.FormatDSN()

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetConnMaxLifetime(5 * time.Second)
	db.SetMaxOpenConns(1)

	rows, err := db.Query(
		"SELECT TABLE_NAME, TABLE_ROWS FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? ORDER BY TABLE_NAME",
		schema,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tables = []string{}
	for rows.Next() {
		var tableName string
		var tableRows sql.NullInt64
		if err := rows.Scan(&tableName, &tableRows); err == nil {
			if tableRows.Valid {
				tables = append(tables, fmt.Sprintf("%-40s  (%d rows)", tableName, tableRows.Int64))
			} else {
				tables = append(tables, tableName)
			}
		}
	}
	return tables, rows.Err()
}

// OpenInHeidiSQL 使用 HeidiSQL 圖形介面軟體開啟 MariaDB
func (a *App) OpenInHeidiSQL() error {
	if len(a.scanRes.HeidiSQLList) == 0 {
		return fmt.Errorf("%s", i18n.T("找不到已安裝的 HeidiSQL 執行檔，請確認 HeidiSQL 是否在 bin/ 中"))
	}

	heidiPath := a.scanRes.HeidiSQLList[0].ExePath
	portVal := a.appCfg.Global.MariaDBPort
	if portVal <= 0 {
		portVal = 3306
	}
	user := a.appCfg.Global.MariaDBUser
	if user == "" {
		user = "root"
	}

	cmd := exec.Command(heidiPath, "-h=127.0.0.1", fmt.Sprintf("-P=%d", portVal), fmt.Sprintf("-u=%s", user))
	if err := cmd.Start(); err != nil {
		return fmt.Errorf(i18n.T("啟動 HeidiSQL 失敗: %w"), err)
	}

	go cmd.Wait()
	return nil
}

// ==========================================
// 6. 專案路徑與框架自動偵測 API
// ==========================================

// ProjectDetectResult 專案路徑偵測結果
type ProjectDetectResult struct {
	Name        string   `json:"name"`
	Domains     []string `json:"domains"`
	Type        string   `json:"type"`
	RuntimeType string   `json:"runtime_type"`
	RuntimePort int      `json:"runtime_port"`
	PHPVersion  string   `json:"php_version"`
}

// laravelPHPMapping 結構體用於解析 Laravel 與 PHP 版本的對應
type laravelPHPMapping struct {
	Mappings []struct {
		Laravel string `json:"laravel"`
		PHP     string `json:"php"`
	} `json:"mappings"`
	Fallback string `json:"fallback"`
}

// DetectProjectPath 偵測專案物理目錄的資訊，包含自動生成的名稱、網域別名、專案類型與執行環境等
func (a *App) DetectProjectPath(path string) (*ProjectDetectResult, error) {
	if path == "" {
		return nil, fmt.Errorf("%s", i18n.T("路徑不能為空"))
	}

	fi, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("路徑無效或不存在: %w"), err)
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%s", i18n.T("選擇的路徑不是一個有效的資料夾"))
	}

	folderName := filepath.Base(path)

	// 1. 生成專案名稱：底線與空格轉橫線，並進行檔名/安全字元清洗
	sanitizedName := strings.ReplaceAll(folderName, "_", "-")
	sanitizedName = config.SanitizeProjectName(sanitizedName)

	// 2. 生成網域：僅保留英數字與橫線，前後加 local- 與 .test
	domainName := strings.ToLower(folderName)
	domainName = strings.ReplaceAll(domainName, "_", "-")
	reg := regexp.MustCompile(`[^a-z0-9]+`)
	domainName = reg.ReplaceAllString(domainName, "-")
	domainName = strings.Trim(domainName, "-")
	if domainName == "" {
		domainName = "project"
	}
	recommendedDomain := fmt.Sprintf("local-%s.test", domainName)

	// 3. 偵測 Preset 專案類型與執行環境
	detRes := preset.DetectProjectPreset(path)
	projectType := detRes.Type
	runtimeType := detRes.Runtime
	runtimePort := detRes.Port
	phpVersion := ""

	// 當偵測到 runtime 屬於 node/bun 項目時，實施精確環境偵測，直接解析為 node 或是 bun，全無則提示錯誤
	if runtimeType == preset.RuntimeAuto {
		hasNode := false
		hasBun := false

		// 1. 檢查系統環境中是否有 node
		if _, err := exec.LookPath("node"); err == nil {
			hasNode = true
		}
		// 2. 檢查系統環境中是否有 bun
		if _, err := exec.LookPath("bun"); err == nil {
			hasBun = true
		}

		// 3. 如果系統都沒有，檢查內建 /bin 目錄
		if !hasNode && !hasBun {
			if a.scanRes == nil {
				res, _ := scanner.ScanBinDir(a.baseDir)
				a.scanRes = res
			}
			if a.scanRes != nil {
				if len(a.scanRes.NodeList) > 0 {
					hasNode = true
				}
				if len(a.scanRes.BunList) > 0 {
					hasBun = true
				}
			}
		}

		// 優先有 node 用 node，有 bun 用 bun，如果都沒有，拋出錯誤提示
		if hasNode {
			runtimeType = preset.RuntimeNode
		} else if hasBun {
			runtimeType = preset.RuntimeBun
		} else {
			return nil, fmt.Errorf("%s", i18n.T("偵測到此項目為 Node.js 專案，但您的系統與內建環境中皆未安裝 Node.js 或 Bun 運行環境。\n\n請先安裝 Node.js 或 Bun 運行環境，以確保專案能正常啟動。"))
		}
	}

	// 4. Laravel PHP 專屬匹配
	if projectType == preset.TypeLaravel {
		laravelRes := detect.DetectLaravel(path)
		mapping, fallback := a.loadLaravelPHPMapping()
		phpVersion = a.getRecommendedPHPVersion(laravelRes.Version, mapping, fallback)
	}

	return &ProjectDetectResult{
		Name:        sanitizedName,
		Domains:     []string{recommendedDomain},
		Type:        projectType,
		RuntimeType: runtimeType,
		RuntimePort: runtimePort,
		PHPVersion:  phpVersion,
	}, nil
}

// loadLaravelPHPMapping 載入 Laravel PHP 版本推薦映射設定
func (a *App) loadLaravelPHPMapping() (map[string]string, string) {
	mappingFile := filepath.Join(a.baseDir, "conf", "php", "laravel-php-mapping.json")
	data, err := os.ReadFile(mappingFile)
	if err != nil {
		return nil, "8.2"
	}

	var m laravelPHPMapping
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, "8.2"
	}

	result := make(map[string]string)
	for _, item := range m.Mappings {
		result[item.Laravel] = item.PHP
	}
	return result, m.Fallback
}

// getRecommendedPHPVersion 依據 Laravel 版本取得推薦的 PHP 版本，並驗證是否已在本機安裝
func (a *App) getRecommendedPHPVersion(laravelVersion string, mapping map[string]string, fallback string) string {
	if laravelVersion == "" {
		return a.validatePHPMajorVersion(fallback)
	}

	if php, ok := mapping[laravelVersion]; ok {
		validated := a.validatePHPMajorVersion(php)
		if validated != "" {
			return validated
		}
	}

	if strings.HasPrefix(laravelVersion, "<") {
		if php, ok := mapping["<"+a.laravelMajorStr(laravelVersion)]; ok {
			validated := a.validatePHPMajorVersion(php)
			if validated != "" {
				return validated
			}
		}
		return a.validatePHPMajorVersion(fallback)
	}

	if strings.HasPrefix(laravelVersion, ">=") || strings.HasPrefix(laravelVersion, ">") {
		if php, ok := mapping[">="+a.laravelMajorStr(laravelVersion)]; ok {
			validated := a.validatePHPMajorVersion(php)
			if validated != "" {
				return validated
			}
		}
	}

	laravelMajor := a.parseLaravelMajor(laravelVersion)
	if laravelMajor == 0 {
		return a.validatePHPMajorVersion(fallback)
	}

	for laravelMajor > 0 {
		key := strconv.Itoa(laravelMajor) + ".x"
		if php, ok := mapping[key]; ok {
			validated := a.validatePHPMajorVersion(php)
			if validated != "" {
				return validated
			}
		}
		laravelMajor--
	}

	return a.validatePHPMajorVersion(fallback)
}

func (a *App) laravelMajorStr(version string) string {
	version = strings.TrimPrefix(version, "<")
	version = strings.TrimPrefix(version, ">=")
	version = strings.TrimPrefix(version, ">")
	return strings.TrimSuffix(version, ".x")
}

func (a *App) parseLaravelMajor(version string) int {
	majorStr := a.laravelMajorStr(version)
	if majorStr == "" {
		return 0
	}
	major, err := strconv.Atoi(majorStr)
	if err != nil {
		return 0
	}
	return major
}

func (a *App) validatePHPMajorVersion(majorVersion string) string {
	if a.scanRes == nil {
		return ""
	}
	for _, info := range a.scanRes.PHPList {
		if info.MajorMin == majorVersion {
			return majorVersion
		}
	}
	return ""
}

// StartTerminalSession 啟動一個新終端會話，並回傳會話 ID
func (a *App) StartTerminalSession(projName string, cols int, rows int) (string, error) {
	if a.termMgr == nil {
		return "", fmt.Errorf("%s", i18n.T("終端管理器未初始化"))
	}

	var proj *config.ProjectConfig
	for i := range a.appCfg.Projects {
		if a.appCfg.Projects[i].Name == projName {
			proj = &a.appCfg.Projects[i]
			break
		}
	}

	var preferredCwd string
	if proj != nil {
		preferredCwd = a.appCfg.GetProjectPhysicalRoot(*proj, a.baseDir)
	} else {
		preferredCwd = filepath.Join(a.baseDir, "www")
	}

	// 專案 root_path 可能指向不存在的目錄（例如自訂路徑被移動/刪除），
	// ConPTY 會因無效工作目錄啟動失敗，這裡先解析並回退到可用路徑。
	cwd, err := terminal.ResolveWorkDir(preferredCwd, a.baseDir)
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("找不到可用的終端工作目錄"), err)
	}

	shellPath, err := terminal.ResolveShell(a.appCfg.Global.TerminalShell)
	if err != nil {
		return "", err
	}

	var sessionID string
	var sessionIDMu sync.RWMutex

	realOnOutput := func(data string) {
		sessionIDMu.RLock()
		sID := sessionID
		sessionIDMu.RUnlock()
		a.emitEvent("terminal_output", map[string]string{
			"sessionId": sID,
			"data":      data,
		})
	}

	realOnExit := func() {
		sessionIDMu.RLock()
		sID := sessionID
		sessionIDMu.RUnlock()
		a.emitEvent("terminal_exit", map[string]string{
			"sessionId": sID,
		})
	}

	sID, err := a.termMgr.StartTerminal(projName, shellPath, cwd, cols, rows, realOnOutput, realOnExit)
	if err != nil {
		return "", err
	}

	sessionIDMu.Lock()
	sessionID = sID
	sessionIDMu.Unlock()

	return sID, nil
}

// SendTerminalInput 傳送輸入字元或指令到終端會話
func (a *App) SendTerminalInput(sessionID string, data string) error {
	if a.termMgr == nil {
		return fmt.Errorf("%s", i18n.T("終端管理器未初始化"))
	}
	return a.termMgr.Write(sessionID, data)
}

// ResizeTerminal 調整指定終端會話的視窗大小
func (a *App) ResizeTerminal(sessionID string, cols int, rows int) error {
	if a.termMgr == nil {
		return fmt.Errorf("%s", i18n.T("終端管理器未初始化"))
	}
	return a.termMgr.Resize(sessionID, cols, rows)
}

// StopTerminalSession 主動停止並銷毀指定終端會話
func (a *App) StopTerminalSession(sessionID string) {
	if a.termMgr != nil {
		a.termMgr.Stop(sessionID)
	}
}

// RestartApp 儲存目前服務狀態，安全釋放鎖，並重啟 WinCMP
func (a *App) RestartApp() error {
	a.quittingMu.Lock()
	a.quitting = true
	a.quittingMu.Unlock()

	a.handleLog("system", i18n.T("正在準備重啟 WinCMP..."))

	// 提前釋放單實例鎖，讓新啟動的行程順利取得鎖
	singleinstance.Release()

	execPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf(i18n.T("無法取得執行檔路徑: %w"), err)
	}

	cmd := exec.Command(execPath, "--restart")
	cmd.Dir = a.baseDir
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x01000000, // CREATE_BREAKAWAY_FROM_JOB
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf(i18n.T("自動重啟失敗: %w"), err)
	}

	a.quitApplication()
	return nil
}

// ─── 系統版本與權限 API ──────────────────────────────

var (
	shell32           = syscall.NewLazyDLL("shell32.dll")
	procIsUserAnAdmin = shell32.NewProc("IsUserAnAdmin")
)

// GetAppVersion 獲取當前應用程式版本號
func (a *App) GetAppVersion() string {
	return AppVersion
}

// IsAdmin 檢查當前進程是否以系統管理員權限啟動
func (a *App) IsAdmin() bool {
	ret, _, _ := procIsUserAnAdmin.Call()
	return ret != 0
}

// buildCaddyfileContent 根據專案配置生成 Caddyfile 的內容字串
func (a *App) buildCaddyfileContent(proj config.ProjectConfig) (string, error) {
	var domainsStr string
	if len(proj.Domains) > 0 {
		domainsStr = strings.Join(proj.Domains, ", ")
	} else {
		domainsStr = "local-" + proj.Name + ".test"
	}

	content := fmt.Sprintf("%s {\n", domainsStr)

	// SSL 設定
	if proj.UseSSL {
		crt := a.appCfg.GetSSLCertPath(proj, a.baseDir)
		key := a.appCfg.GetSSLKeyPath(proj, a.baseDir)
		certExists := crt != "" && key != ""
		var safeCrt, safeKey string
		if certExists {
			var crtErr, keyErr error
			safeCrt, crtErr = a.validateCaddyPath(crt)
			safeKey, keyErr = a.validateCaddyPath(key)
			if crtErr != nil || keyErr != nil {
				certExists = false
			} else {
				if _, err := os.Stat(crt); os.IsNotExist(err) {
					certExists = false
				} else if _, err := os.Stat(key); os.IsNotExist(err) {
					certExists = false
				}
			}
		}
		if certExists {
			content += fmt.Sprintf("\ttls %s %s\n", safeCrt, safeKey)
		} else {
			content += "\ttls internal\n"
		}
	}

	content += "\timport common_dev\n"

	appendStaticPHPDirectives := func(indent string) {
		root := a.appCfg.GetProjectRoot(proj, a.baseDir)
		root = strings.ReplaceAll(root, "\\", "/")
		content += fmt.Sprintf("%sroot * %s\n", indent, root)

		if proj.PHPVersion != "" {
			phpVerStr := strings.ReplaceAll(proj.PHPVersion, ".", "")
			content += fmt.Sprintf("%simport php%s\n", indent, phpVerStr)
		}

		content += fmt.Sprintf("%simport static_site\n", indent)
	}

	if proj.Type == preset.TypeLaravelWebSocket {
		port := proj.RuntimePort
		if port == 0 {
			port = preset.GetPreset(proj.Type).DefaultPort
			if port == 0 {
				port = 6001
			}
		}
		content += fmt.Sprintf("\thandle /app/* {\n\t\treverse_proxy 127.0.0.1:%d\n\t}\n", port)
		content += fmt.Sprintf("\thandle /apps/* {\n\t\treverse_proxy 127.0.0.1:%d\n\t}\n", port)
		content += "\thandle {\n"
		appendStaticPHPDirectives("\t\t")
		content += "\t}\n"
	} else if proj.Type == preset.TypeLaravelVite {
		port := proj.RuntimePort
		if port == 0 {
			port = preset.GetPreset(proj.Type).DefaultPort
			if port == 0 {
				port = 5173
			}
		}
		vitePaths := []string{"/@vite/*", "/@react-refresh", "/resources/*", "/node_modules/*", "/@fs/*"}
		for _, vp := range vitePaths {
			content += fmt.Sprintf("\thandle %s {\n\t\treverse_proxy 127.0.0.1:%d\n\t}\n", vp, port)
		}
		content += "\thandle {\n"
		appendStaticPHPDirectives("\t\t")
		content += "\t}\n"
	} else if preset.IsRuntimeProject(proj.Type) {
		port := proj.RuntimePort
		if port == 0 {
			port = 3000
		}
		content += fmt.Sprintf("\treverse_proxy localhost:%d\n", port)
	} else {
		appendStaticPHPDirectives("\t")
	}
	content += "}\n"
	return content, nil
}

// OpenProjectCaddyfile 檢查並開啟指定專案的 Caddy 配置文件
func (a *App) OpenProjectCaddyfile(projectName string) error {
	if projectName == "" {
		return fmt.Errorf("%s", i18n.T("專案名稱不能為空"))
	}

	// 1. 尋找專案設定
	var targetProj *config.ProjectConfig
	for i := range a.appCfg.Projects {
		if a.appCfg.Projects[i].Name == projectName {
			targetProj = &a.appCfg.Projects[i]
			break
		}
	}

	if targetProj == nil {
		return fmt.Errorf(i18n.T("找不到專案 %s"), projectName)
	}

	// 2. 推導路徑
	sitesDir := filepath.Join(a.baseDir, "conf", "sites")
	caddyPath := filepath.Join(sitesDir, targetProj.Name+".caddy")

	// 3. 確保檔案存在，如果不存在且專案啟用，則為其產生
	if _, err := os.Stat(caddyPath); os.IsNotExist(err) {
		// 呼叫 generateCaddyfiles 重新產生所有設定檔
		if err := a.generateCaddyfiles(); err != nil {
			return fmt.Errorf(i18n.T("產生 Caddy 配置文件失敗: %w"), err)
		}
	}

	// 4. 再次檢查是否真的產生成功（如果專案沒啟用，generateCaddyfiles 不會產生它）
	// 如果專案未啟用，我們手動為其單獨產生一個臨時/預設 Caddyfile 以供查看
	if _, err := os.Stat(caddyPath); os.IsNotExist(err) {
		content, err := a.buildCaddyfileContent(*targetProj)
		if err != nil {
			return fmt.Errorf(i18n.T("產生 Caddy 配置文件內容失敗: %w"), err)
		}
		if err := os.WriteFile(caddyPath, []byte(content), 0600); err != nil {
			return fmt.Errorf(i18n.T("寫入 Caddy 設定檔 %s 失敗: %w"), caddyPath, err)
		}
	}

	// 5. 使用系統預設關聯程式開啟檔案（無關聯時自動以記事本開啟）
	return openFileWithFallback(caddyPath)
}

// LogEntry 描述一筆日誌記錄
type LogEntry struct {
	Text string `json:"text"`
	Time string `json:"time"`
}

// LogFileInfo 描述分類日誌檔位置與是否存在
type LogFileInfo struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Exists bool   `json:"exists"`
}

// categoryLogFilePath 統一計算分類當天日誌檔路徑（與寫入端檔名規則一致）
func (a *App) categoryLogFilePath(category string, subCategory string) string {
	catKey := strings.ToLower(strings.TrimSpace(category))
	dateStr := time.Now().Format("2006-01-02")
	logDir := filepath.Join(a.baseDir, "logs")

	if catKey == "runtime" {
		projName := strings.TrimSpace(subCategory)
		if projName == "" {
			projName = "System"
		}
		return filepath.Join(logDir, fmt.Sprintf("runtime-%s-%s.log", projName, dateStr))
	}
	if catKey == "" {
		catKey = "system"
	}
	return filepath.Join(logDir, fmt.Sprintf("wincmp-%s-%s.log", catKey, dateStr))
}

// GetCategoryLogFilePath 取得指定分類當天日誌檔路徑（含存在與否）
func (a *App) GetCategoryLogFilePath(category string, subCategory string) (*LogFileInfo, error) {
	path := a.categoryLogFilePath(category, subCategory)
	_, err := os.Stat(path)
	exists := err == nil

	// system 若分類檔尚未建立，回退到通用 wincmp-日期.log（舊版/降級寫入）
	if !exists && strings.EqualFold(strings.TrimSpace(category), "system") {
		fallback := filepath.Join(a.baseDir, "logs", fmt.Sprintf("wincmp-%s.log", time.Now().Format("2006-01-02")))
		if _, ferr := os.Stat(fallback); ferr == nil {
			return &LogFileInfo{Path: fallback, Name: filepath.Base(fallback), Exists: true}, nil
		}
	}

	return &LogFileInfo{Path: path, Name: filepath.Base(path), Exists: exists}, nil
}

// OpenCategoryLogFile 開啟指定分類當天日誌檔（系統預設程式，無關聯時以記事本開啟）
func (a *App) OpenCategoryLogFile(category string, subCategory string) error {
	info, err := a.GetCategoryLogFilePath(category, subCategory)
	if err != nil {
		return err
	}
	if !info.Exists {
		return fmt.Errorf("%s: %s", i18n.T("日誌檔案不存在"), info.Path)
	}
	return openFileWithFallback(info.Path)
}

// OpenCategoryLogFolder 開啟指定分類日誌所在資料夾，若日誌檔存在則在檔案總管中反白選中它
func (a *App) OpenCategoryLogFolder(category string, subCategory string) error {
	info, err := a.GetCategoryLogFilePath(category, subCategory)
	if err != nil {
		return err
	}
	if info != nil && info.Exists {
		return a.ShowInExplorer(info.Path)
	}
	// 日誌檔若尚不存在，直接打開 logs 目錄（以 baseDir 作絕對路徑定位）
	base := strings.TrimSpace(a.baseDir)
	if base == "" {
		if execPath, err := os.Executable(); err == nil {
			base = filepath.Dir(execPath)
		} else {
			base, _ = os.Getwd()
		}
	}
	logsDir := filepath.Join(base, "logs")
	_ = os.MkdirAll(logsDir, 0755)
	return a.OpenFolder(logsDir)
}

// GetCategoryLogs 獲取指定分類的當天日誌歷史紀錄
// 支援 system, caddy, mariadb, mailpit, php, runtime 等分類
func (a *App) GetCategoryLogs(category string, subCategory string) ([]LogEntry, error) {
	info, err := a.GetCategoryLogFilePath(category, subCategory)
	if err != nil {
		return nil, err
	}
	filePath := info.Path
	if !info.Exists {
		return []LogEntry{}, nil
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("讀取日誌檔失敗: %w", err)
	}

	lines := strings.Split(string(data), "\n")
	var entries []LogEntry

	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}

		// 解析格式例如: [15:04:05] 日誌內容
		if len(line) >= 11 && line[0] == '[' && line[9] == ']' {
			timeStr := line[1:9]
			textStr := line[11:]
			entries = append(entries, LogEntry{
				Time: timeStr,
				Text: textStr,
			})
		} else {
			// 兜底，萬一沒有時間戳記，使用當前時間作為時間戳記
			entries = append(entries, LogEntry{
				Time: time.Now().Format("15:04:05"),
				Text: line,
			})
		}
	}

	// 限制最多回傳行數（根據設定檔中的 max_log_lines）
	limit := 500
	if a.appCfg != nil && a.appCfg.Global.MaxLogLines > 0 {
		limit = a.appCfg.Global.MaxLogLines
	}
	if len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}

	return entries, nil
}

// CheckNewVersion 檢查是否有新版本可用；支援 force 參數強制穿透快取連線檢查
func (a *App) CheckNewVersion(force bool) (*updater.ReleaseInfo, error) {
	info, err := updater.CheckNewVersionOpt(AppVersion, force)
	if err != nil {
		return info, err
	}
	if info != nil && a.appCfg != nil {
		changed := a.appCfg.Global.HasUpdateAvailable != info.HasUpdate
		if info.HasUpdate && a.appCfg.Global.LatestUpdateVersion != info.LatestVersion {
			changed = true
		}
		if changed {
			a.persistUpdateCheckResult(info.HasUpdate, info.LatestVersion)
		}
		a.emitEvent("update_status", map[string]interface{}{
			"has_update": info.HasUpdate,
		})
		if info.HasUpdate {
			a.emitUpdateAvailable(
				info.LatestVersion,
				info.ReleaseNotes,
				info.PublishedAt,
				info.DownloadURL,
				info.AssetType,
			)
		}
	}
	return info, nil
}

// GetReleaseNotesByTag 按需取得指定版本的雙語更新說明（供版本更新頁下拉切換瀏覽歷史版本）
func (a *App) GetReleaseNotesByTag(tag string) (*updater.ReleaseHistoryItem, error) {
	return updater.FetchReleaseNotesByTag(tag)
}

// StartAutoUpdate 啟動自動下載並更新覆蓋
func (a *App) StartAutoUpdate(downloadURL string, assetType string) error {
	a.handleLog("system", i18n.Tfmt("開始下載新版本：%s (類型: %s)...", downloadURL, assetType))

	// 取得當前緩存 Release 資訊中的預期 SHA-256（若有）
	expectedSHA := updater.GetExpectedSHA256(downloadURL)

	// 在協程中執行更新，避免阻塞 Wails
	go func() {
		newExePath, err := updater.DownloadAndUpdate(downloadURL, assetType, expectedSHA, a.baseDir, func(current, total int64) {
			var percent float64 = 0
			if total > 0 {
				percent = float64(current) / float64(total)
			}

			// 將下載進度推送到前端
			a.emitEvent("update_progress", map[string]interface{}{
				"status":    "downloading",
				"percent":   percent,
				"currentMB": float64(current) / 1024 / 1024,
				"totalMB":   float64(total) / 1024 / 1024,
			})
		})

		if err != nil {
			a.handleErrorLog("system", i18n.T("自動更新失敗"), err)
			a.emitEvent("update_progress", map[string]interface{}{
				"status": "error",
				"error":  err.Error(),
			})
			return
		}

		a.handleLog("system", i18n.T("自動更新成功，程式即將重啟！"))
		a.emitEvent("update_progress", map[string]interface{}{
			"status": "completed",
		})

		// 在啟動新版之前先持久化目前服務狀態並安全停止所有子服務，避免新版搶先啟動時撞 Port
		a.saveLastServiceState()
		a.stopAllServices()
		process.WaitForProcessesInDirExit(filepath.Join(a.baseDir, "bin"), 2*time.Second,
			"php-cgi.exe", "caddy.exe", "mariadbd.exe", "mailpit.exe", "redis-server.exe",
		)

		// 在啟動新版本前重置 update 標記，避免跨進程競爭寫入 conf/wincmp.json；若啟動失敗再還原
		prevHasUpdate, prevLatestVer, prevCheckTime := a.snapshotUpdateCheckResult()
		a.persistUpdateCheckResult(false, "")

		// 提前釋放單實例鎖，讓新啟動的行程順利取得鎖
		singleinstance.Release()

		// 啟動新版本
		cmd := exec.Command(newExePath, "--restart")
		cmd.Dir = a.baseDir
		cmd.SysProcAttr = &syscall.SysProcAttr{
			CreationFlags: 0x01000000, // CREATE_BREAKAWAY_FROM_JOB
		}

		if err := cmd.Start(); err != nil {
			a.handleErrorLog("system", i18n.T("啟動新版本失敗，正在自動復原原版本..."), err)

			// 啟動失敗時緊急回滾：刪除新版 exe，復原原版本 .old，並恢復更新提醒狀態
			if rollbackErr := updater.RollbackUpdate(newExePath); rollbackErr != nil {
				a.handleErrorLog("system", i18n.T("自動復原原版本失敗"), rollbackErr)
			} else {
				a.handleLog("system", i18n.T("已成功復原原版本程式，您可以繼續正常使用。"))
			}
			a.restoreUpdateCheckResult(prevHasUpdate, prevLatestVer, prevCheckTime)

			// 重新搶回單實例鎖
			_, _ = singleinstance.TryAcquire()

			a.emitEvent("update_progress", map[string]interface{}{
				"status": "error",
				"error":  i18n.Tfmt("新版本啟動失敗（可能受防毒軟體或權限攔截），已自動為您復原原版本。\n\n建議指引：\n請前往官方 Releases 頁面手動下載更新包：\n%s", downloadURL),
			})
			return // 終止流程，絕不退出，讓用戶能繼續使用原版本！
		}

		// 給予前端極短緩衝接收 completed 事件後關閉日誌並退出舊進程
		time.Sleep(150 * time.Millisecond)
		a.closeAllLogWriters()
		os.Exit(0)
	}()

	return nil
}

// GetDefaultCommandTemplate 根據專案類型與執行器類型取得預設指令模板
func (a *App) GetDefaultCommandTemplate(typeID string, runtimeType string) (string, error) {
	hasNode := false
	hasBun := false

	// 檢查系統環境
	if _, err := exec.LookPath("node"); err == nil {
		hasNode = true
	}
	if _, err := exec.LookPath("bun"); err == nil {
		hasBun = true
	}

	// 檢查內建環境
	if a.scanRes != nil {
		if len(a.scanRes.NodeList) > 0 {
			hasNode = true
		}
		if len(a.scanRes.BunList) > 0 {
			hasBun = true
		}
	}

	return preset.GetDefaultCommandTemplate(typeID, runtimeType, hasNode, hasBun), nil
}

// ShowMainWindow 供前端完成初始化與主題套用後呼叫，用以顯示主視窗
func (a *App) ShowMainWindow() error {
	a.windowHiddenMu.Lock()
	a.windowHidden = false
	a.windowHiddenMu.Unlock()
	a.showMainWindow()
	return nil
}

// GetPortOccupiedProcess 獲取佔用指定端口的進程資訊
func (a *App) GetPortOccupiedProcess(port int) (*process.OccupiedProcessInfo, error) {
	return process.GetPortOccupiedProcess(port)
}

// KillProcessByPort 強制結束佔用指定端口的進程
func (a *App) KillProcessByPort(port int) error {
	return process.KillProcessByPort(port)
}

// ==========================================
// 12. Redis 資料庫瀏覽器 API
// ==========================================

// redisPort 回傳設定中的 Redis 端口，未設定時預設 6379
func (a *App) redisPort() int {
	if a.appCfg != nil && a.appCfg.Global.RedisPort > 0 {
		return a.appCfg.Global.RedisPort
	}
	return 6379
}

// redisAddr 回傳本機 Redis 連線位址
func (a *App) redisAddr() string {
	return fmt.Sprintf("127.0.0.1:%d", a.redisPort())
}

// RedisPing 檢查本機 Redis 是否連線成功
func (a *App) RedisPing() (bool, error) {
	return redisexplorer.Ping(a.redisAddr())
}

// RedisGetDBList 獲取本機 Redis 0~15 號資料庫資訊
func (a *App) RedisGetDBList() ([]redisexplorer.RedisDBInfo, error) {
	return redisexplorer.GetDBList(a.redisAddr())
}

// RedisScanResult 封裝 Scan 查詢結果
type RedisScanResult struct {
	Keys       []redisexplorer.RedisKeyItem `json:"keys"`
	NextCursor uint64                       `json:"next_cursor"`
}

// RedisScanKeys 分頁安全掃描指定 DB 的 Keys
func (a *App) RedisScanKeys(db int, cursor uint64, match string, count int64) (*RedisScanResult, error) {
	keys, nextCursor, err := redisexplorer.ScanKeys(a.redisAddr(), db, cursor, match, count)
	if err != nil {
		return nil, err
	}
	return &RedisScanResult{
		Keys:       keys,
		NextCursor: nextCursor,
	}, nil
}

// RedisGetKeyDetail 獲取特定 Key 的詳細資料
func (a *App) RedisGetKeyDetail(db int, key string) (*redisexplorer.RedisKeyDetail, error) {
	return redisexplorer.GetKeyDetail(a.redisAddr(), db, key)
}
