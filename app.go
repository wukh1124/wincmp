package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"gopkg.in/natefinch/lumberjack.v2"

	"fyne.io/systray"
	"wincmp/internal/composer"
	"wincmp/internal/config"
	"wincmp/internal/i18n"
	"wincmp/internal/process"
	"wincmp/internal/resource"
	"wincmp/internal/scanner"
	"wincmp/internal/singleinstance"

	"wincmp/internal/terminal"
	"wincmp/internal/updater"
)

// App struct
type App struct {
	ctx             context.Context
	wailsApp        *application.App
	mainWin         *application.WebviewWindow
	captureReadOnly bool
	baseDir         string
	procMgr    *process.Manager
	resMonitor *resource.Monitor
	appCfg      *config.WincmpConfig
	scanRes     *scanner.ScanResult
	termMgr     *terminal.Manager
	composerMgr *composer.Manager

	// 日誌寫入器相關
	appLogWriter      *lumberjack.Logger
	errorLogCache     sync.Map
	runtimeLogWriters map[string]*lumberjack.Logger
	runtimeLogMu      sync.RWMutex

	// 資料庫連線池相關
	dbPool    *sql.DB
	dbPoolMu  sync.Mutex
	dbPoolDSN string

	saveStateMu sync.Mutex
	startProjMu sync.Mutex
	scanMu      sync.Mutex
	isRestart   bool

	// CLI Shim 自動同步指紋狀態與串行鎖
	cliSyncMu             sync.Mutex
	cliLastFingerprint    string
	cliLastBinFingerprint string

	// 啟動恢復服務狀態追蹤（用於通知前端正在自動恢復，避免閃現啟動按鈕）
	restoringMu       sync.RWMutex
	restoringServices map[string]bool
	restorePending    bool

	quitting       bool
	quittingMu     sync.RWMutex
	trayShowItem   *systray.MenuItem
	trayQuitItem   *systray.MenuItem
	windowHidden   bool
	windowHiddenMu sync.RWMutex
}

// NewApp 建立一個新的 App 實例
func NewApp() *App {
	baseDir, _ := os.Getwd()
	if execPath, err := os.Executable(); err == nil {
		baseDir = filepath.Dir(execPath)
	}
	return &App{
		baseDir:           baseDir,
		runtimeLogWriters: make(map[string]*lumberjack.Logger),
		restoringServices: make(map[string]bool),
		windowHidden:      true, // 預設隱藏啟動
	}
}

// resolveRuntimeBaseDir 解析執行期工作目錄：
// 1. 若透過 WINCMP_DEV_DIR 顯式指定，優先採用該目錄（相容 Wails v2/v3 各類 dev 啟動方式）；
// 2. 若執行檔位於專案根目錄下的 build/bin，且根目錄存在專案標記檔（go.mod / wails.json / wails.yaml / build/config.yml），
//    自動隔離至 build/dev，避免編譯清理或測試資料污染源碼樹。
func resolveRuntimeBaseDir(execDir string, devDirEnv string) string {
	if trimmed := strings.TrimSpace(devDirEnv); trimmed != "" {
		target := filepath.Clean(trimmed)
		if !filepath.IsAbs(target) {
			if abs, err := filepath.Abs(target); err == nil {
				target = abs
			}
		}
		_ = os.MkdirAll(target, 0755)
		return target
	}

	cleanedExecDir := filepath.Clean(execDir)
	binDirName := filepath.Base(cleanedExecDir)
	buildDir := filepath.Dir(cleanedExecDir)
	buildDirName := filepath.Base(buildDir)
	projectRoot := filepath.Dir(buildDir)

	if strings.EqualFold(binDirName, "bin") && strings.EqualFold(buildDirName, "build") {
		if hasWinCMPProjectMarker(projectRoot) {
			devDir := filepath.Join(projectRoot, "build", "dev")
			_ = os.MkdirAll(devDir, 0755)
			return devDir
		}
	}

	return cleanedExecDir
}

// hasWinCMPProjectMarker 檢查目錄是否為 WinCMP 原始碼專案根目錄（同時相容 Wails v2 與 v3 配置）
func hasWinCMPProjectMarker(projectRoot string) bool {
	markers := []string{
		filepath.Join(projectRoot, "wails.json"),
		filepath.Join(projectRoot, "wails.yaml"),
		filepath.Join(projectRoot, "build", "config.yml"),
		filepath.Join(projectRoot, "go.mod"),
	}
	for _, marker := range markers {
		if info, err := os.Stat(marker); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}


// emitEvent 透過 Wails v3 EventManager 向前端推播事件
func (a *App) emitEvent(name string, data ...any) {
	if a.wailsApp != nil {
		a.wailsApp.Event.Emit(name, data...)
	}
}

// showMainWindow 顯示主視窗
func (a *App) showMainWindow() {
	if a.mainWin != nil {
		a.mainWin.Show()
	}
}

// unminimiseMainWindow 還原最小化的主視窗
func (a *App) unminimiseMainWindow() {
	if a.mainWin != nil {
		a.mainWin.UnMinimise()
	}
}

// hideMainWindow 隱藏主視窗
func (a *App) hideMainWindow() {
	if a.mainWin != nil {
		a.mainWin.Hide()
	}
}

// quitApplication 觸發 Wails v3 應用程式正常退出流程
func (a *App) quitApplication() {
	if a.wailsApp != nil {
		a.wailsApp.Quit()
	}
}

// ServiceStartup 在應用程式啟動時由 Wails v3 自動呼叫，保存 context 並初始化後端模組
func (a *App) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	a.ctx = ctx
	if isServerMode {
		a.windowHiddenMu.Lock()
		a.windowHidden = false
		a.windowHiddenMu.Unlock()
	}

	// 1. 取得執行檔所在目錄作為基準路徑
	execPath, err := os.Executable()
	if err != nil {
		a.baseDir, _ = os.Getwd()
	} else {
		a.baseDir = filepath.Dir(execPath)
	}

	// 若在開發除錯模式（或透過 WINCMP_DEV_DIR 顯式指定），將執行目錄隔離至 build/dev，
	// 避免編譯清理清空已下載的依賴與測試配置，同時徹底隔離專案源碼根目錄。
	a.baseDir = resolveRuntimeBaseDir(a.baseDir, os.Getenv("WINCMP_DEV_DIR"))

	// 啟動時清理殘留的舊版本檔案及臨時目錄
	updater.CleanupOldVersion(a.baseDir)

	// 在載入設定檔前，自動檢測並釋放預設設定檔到 conf/
	if err := config.RestoreDefaultConf(a.baseDir); err != nil {
		a.handleErrorLog("system", i18n.T("釋放預設設定檔失敗"), err)
	}

	// 確保基礎合規與說明文檔存在（特別是獨立 exe 首次執行展開時）
	EnsureBaseDocumentation(a.baseDir)

	// 2. 載入設定檔以套用語言與全域設定
	cfgPath := filepath.Join(a.baseDir, "conf", "wincmp.json")
	a.appCfg, err = config.Load(cfgPath)
	if err != nil {
		// 載入失敗則初始化預設設定
		a.appCfg = &config.WincmpConfig{
			Global: config.GlobalConfig{
				DefaultWWW:       "www",
				DefaultSSL:       "conf/ssl",
				RestoreLastState: true,
				MinimizeToTray:   false,
				AutoUpdateHosts:  true,
				Language:         config.GetSystemLanguage(),
			},
		}
	}
	i18n.SetLanguage(a.appCfg.Global.Language)

	// 在背景掃描與視窗顯示前先標記待恢復狀態，避免前端首幀誤顯示「啟動服務」按鈕
	a.initRestorePendingState()

	// 校驗設定檔中的歷史更新標記：若目前運行版本已大於等於標記版本，自動清理紅點標記
	if a.appCfg.Global.HasUpdateAvailable && a.appCfg.Global.LatestUpdateVersion != "" {
		if updater.CompareVersions(a.appCfg.Global.LatestUpdateVersion, AppVersion) <= 0 {
			a.appCfg.Global.HasUpdateAvailable = false
			a.appCfg.Global.LatestUpdateVersion = ""
			_ = a.appCfg.Save(cfgPath)
		}
	}

	// 3. 初始化 Lumberjack 檔案日誌寫入器
	a.initLogWriters()

	// 自動清理過期日誌檔案
	go a.cleanExpiredLogs()

	a.handleLog("system", i18n.T("WinCMP 控制面板正在啟動..."))
	a.handleLog("system", i18n.Tfmt("專案根目錄: %s", a.baseDir))
	if err != nil {
		a.handleErrorLog("system", i18n.T("無法載入設定檔"), err)
	} else {
		a.handleLog("system", i18n.Tfmt("  ✓ 設定檔已載入 (%d 個專案)", len(a.appCfg.Projects)))
	}

	// 4. 定義並連接日誌推送函式到進程管理器
	logFn := func(category string, msg string) {
		a.handleLog(category, msg)
	}

	errLogFn := func(category string, contextMsg string, err error) {
		a.handleErrorLog(category, contextMsg, err)
	}

	// 5. 初始化程序管理器
	a.procMgr = process.NewManager(a.baseDir, logFn, errLogFn)

	// 5.5 初始化資源監控器
	a.resMonitor = resource.NewAppResourceMonitor(a.procMgr)

	// 5.6 初始化終端管理器
	a.termMgr = terminal.NewManager()

	// 5.7 初始化 Composer 執行管理器
	a.composerMgr = composer.NewManager(a.baseDir)

	// 6. 啟動背景掃描與服務狀態恢復 (避免阻塞 Wails 視窗顯示與 JS 載入)
	go func() {
		a.handleLog("system", i18n.T("掃描 ./bin 目錄中的服務版本..."))
		scanRes, err := a.ensureScanResult()
		if err != nil {
			a.handleErrorLog("system", i18n.T("掃描服務版本失敗"), err)
		} else {
			if len(scanRes.CaddyList) > 0 {
				a.handleLog("system", i18n.Tfmt("  ✓ 找到 Caddy 版本: [%s]", scanRes.CaddyList[0].Version))
			} else {
				a.handleLog("system", i18n.T("  ✗ 未找到 Caddy"))
			}
			if len(scanRes.MariaDBList) > 0 {
				a.handleLog("system", i18n.Tfmt("  ✓ 找到 MariaDB 版本: [%s]", scanRes.MariaDBList[0].Version))
			} else {
				a.handleLog("system", i18n.T("  ✗ 未找到 MariaDB"))
			}
			if len(scanRes.MailpitList) > 0 {
				a.handleLog("system", i18n.Tfmt("  ✓ 找到 Mailpit 版本: [%s]", scanRes.MailpitList[0].Version))
			} else {
				a.handleLog("system", i18n.T("  ✗ 未找到 Mailpit"))
			}
			if len(scanRes.PHPList) > 0 {
				var phpVers []string
				for _, php := range scanRes.PHPList {
					phpVers = append(phpVers, php.Version)
				}
				a.handleLog("system", i18n.Tfmt("  ✓ 找到 PHP 版本: [%s]", strings.Join(phpVers, ", ")))
			} else {
				a.handleLog("system", i18n.T("  ✗ 未找到 PHP"))
			}
			if len(scanRes.NodeList) > 0 {
				var nodeVers []string
				for _, n := range scanRes.NodeList {
					nodeVers = append(nodeVers, n.Version)
				}
				a.handleLog("system", i18n.Tfmt("  ✓ 找到 Node 版本: [%s]", strings.Join(nodeVers, ", ")))
			} else {
				a.handleLog("system", i18n.T("  ✗ 未找到 Node"))
			}
			if len(scanRes.BunList) > 0 {
				var bunVers []string
				for _, b := range scanRes.BunList {
					bunVers = append(bunVers, b.Version)
				}
				a.handleLog("system", i18n.Tfmt("  ✓ 找到 Bun 版本: [%s]", strings.Join(bunVers, ", ")))
			}

			if len(scanRes.ComposerList) > 0 {
				a.handleLog("system", i18n.Tfmt("  ✓ 找到 Composer 版本: [%s]", scanRes.ComposerList[0].Version))
			} else {
				a.handleLog("system", i18n.T("  ✗ 未找到 Composer"))
			}
			if len(scanRes.HeidiSQLList) > 0 {
				a.handleLog("system", i18n.Tfmt("  ✓ 找到 HeidiSQL 版本: [%s]", scanRes.HeidiSQLList[0].Version))
			} else {
				a.handleLog("system", i18n.T("  ✗ 未找到 HeidiSQL"))
			}

			a.handleLog("system", i18n.T("掃描 bin/ 目錄完成"))
		}

		// 若為自我更新重啟，先等待舊版遺留的服務子行程完全結束並釋放 Port
		if a.isRestart {
			binDir := filepath.Join(a.baseDir, "bin")
			process.WaitForProcessesInDirExit(binDir, 2*time.Second,
				"php-cgi.exe", "caddy.exe", "mariadbd.exe", "mailpit.exe", "redis-server.exe",
			)
		}

		// 掃描完成、恢復服務前，先校正 PHP 還原狀態並清掉殘留的舊版行程
		a.reconcilePHPRestoreState()

		// 自動同步 bin/cli 下的 PHP / Composer CLI Shim（確保版本升級後自動跟進）
		a.syncCLIShimsOnScan()

		// 啟動輕量 CLI 環境自動同步巡檢（偵測手動增刪 PHP、php.ini 或終端 wincmp-php use 變更）
		go a.startCLIAutoSyncWatcher()

		// 恢復上次關閉前的服務狀態
		a.restoreLastState()
	}()

	// 7. 啟動背景資源監控
	a.startResourceMonitoring()

	// 9. 初始化系統托盤
	a.setupSystray()

	// 10. 啟動啟動訊號監聽（用於單一實例喚回；server 模式略過）
	if !isServerMode {
		singleinstance.ListenForActivation(func() {
			a.windowHiddenMu.Lock()
			a.windowHidden = false
			a.windowHiddenMu.Unlock()
			a.showMainWindow()
			a.unminimiseMainWindow()
			singleinstance.ActivateWindow("WinCMP Control Panel")
		})
	}

	// 11. 啟動定時自動檢查更新
	go a.startUpdateCheckTimer()

	// 12. 安全兜底：5 秒後強行顯示主視窗，避免前端 JavaScript 崩潰導致視窗永久隱形
	if !isServerMode {
		go func() {
			time.Sleep(5 * time.Second)
			a.showMainWindow()
		}()
	}

	return nil
}

// ServiceShutdown 在應用程式關閉時由 Wails v3 自動呼叫，安全停止所有背景服務與子進程並關閉日誌
func (a *App) ServiceShutdown() error {
	a.saveLastServiceState()
	a.stopAllServices()
	a.closeAllLogWriters()
	return nil
}

// stopAllServices 停止所有背景服務、終端會話與資料庫連線池
func (a *App) stopAllServices() {
	if a.procMgr != nil {
		a.procMgr.StopAll()
	}
	if a.termMgr != nil {
		a.termMgr.StopAll()
	}
	if a.composerMgr != nil {
		a.composerMgr.StopAll()
	}
	a.closeDBPool()
}

// closeAllLogWriters 關閉所有日誌寫入器以釋放檔案控制碼
func (a *App) closeAllLogWriters() {
	a.runtimeLogMu.Lock()
	defer a.runtimeLogMu.Unlock()
	for _, w := range a.runtimeLogWriters {
		w.Close()
	}
	if a.appLogWriter != nil {
		a.appLogWriter.Close()
	}
}

// onWindowClosing 在視窗關閉前由 Wails v3 WindowClosing Hook 呼叫。
// 如果設定為「最小化到托盤」，則取消關閉事件並隱藏視窗。
func (a *App) onWindowClosing(e *application.WindowEvent) {
	a.quittingMu.RLock()
	quitting := a.quitting
	a.quittingMu.RUnlock()

	// 如果正在完全退出，就讓它正常關閉
	if quitting {
		return
	}

	// 檢查是否設定了「點擊關閉視窗時縮小至系統托盤」
	if a.appCfg != nil && a.appCfg.Global.MinimizeToTray {
		a.windowHiddenMu.Lock()
		a.windowHidden = true
		a.windowHiddenMu.Unlock()
		a.hideMainWindow()
		e.Cancel() // 阻止應用程式關閉
	}
}

// ==========================================
// 5. 日誌系統內部方法
// ==========================================

// initLogWriters 初始化全域應用程式日誌寫入器
func (a *App) initLogWriters() {
	logDir := filepath.Join(a.baseDir, "logs")
	os.MkdirAll(logDir, 0700)

	retention := 30
	if a.appCfg != nil && a.appCfg.Global.MaxLogRetention > 0 {
		retention = a.appCfg.Global.MaxLogRetention
	}

	a.appLogWriter = &lumberjack.Logger{
		Filename:   filepath.Join(logDir, fmt.Sprintf("wincmp-%s.log", time.Now().Format("2006-01-02"))),
		MaxSize:    10,
		MaxBackups: 0,
		MaxAge:     retention,
		Compress:   true,
	}
}

// getRuntimeLogWriter 取得（或建立）指定專案的 Runtime 日誌寫入器
func (a *App) getRuntimeLogWriter(projectName string) *lumberjack.Logger {
	if projectName == "" {
		return nil
	}

	a.runtimeLogMu.Lock()
	defer a.runtimeLogMu.Unlock()

	if a.runtimeLogWriters == nil {
		a.runtimeLogWriters = make(map[string]*lumberjack.Logger)
	}

	if w, ok := a.runtimeLogWriters[projectName]; ok {
		return w
	}

	logDir := filepath.Join(a.baseDir, "logs")
	os.MkdirAll(logDir, 0700)

	retention := 30
	if a.appCfg != nil && a.appCfg.Global.MaxLogRetention > 0 {
		retention = a.appCfg.Global.MaxLogRetention
	}

	w := &lumberjack.Logger{
		Filename:   filepath.Join(logDir, fmt.Sprintf("runtime-%s-%s.log", projectName, time.Now().Format("2006-01-02"))),
		MaxSize:    10,
		MaxBackups: 0,
		MaxAge:     retention,
		Compress:   true,
	}
	a.runtimeLogWriters[projectName] = w
	return w
}

// getCategoryLogWriter 取得（或建立）指定分類的系統日誌寫入器
func (a *App) getCategoryLogWriter(category string) *lumberjack.Logger {
	catKey := strings.ToLower(category)
	if catKey == "" {
		return nil
	}

	a.runtimeLogMu.Lock()
	defer a.runtimeLogMu.Unlock()

	if a.runtimeLogWriters == nil {
		a.runtimeLogWriters = make(map[string]*lumberjack.Logger)
	}

	// 檔名格式為 wincmp-分類-日期.log，例如 wincmp-caddy-2026-06-04.log
	logKey := "wincmp-" + catKey

	if w, ok := a.runtimeLogWriters[logKey]; ok {
		return w
	}

	logDir := filepath.Join(a.baseDir, "logs")
	os.MkdirAll(logDir, 0700)

	retention := 30
	if a.appCfg != nil && a.appCfg.Global.MaxLogRetention > 0 {
		retention = a.appCfg.Global.MaxLogRetention
	}

	w := &lumberjack.Logger{
		Filename:   filepath.Join(logDir, fmt.Sprintf("wincmp-%s-%s.log", catKey, time.Now().Format("2006-01-02"))),
		MaxSize:    10,
		MaxBackups: 0,
		MaxAge:     retention,
		Compress:   true,
	}
	a.runtimeLogWriters[logKey] = w
	return w
}

// cleanExpiredLogs 清除超出保存期限的歷史日誌檔案
func (a *App) cleanExpiredLogs() {
	retention := 30
	if a.appCfg != nil && a.appCfg.Global.MaxLogRetention > 0 {
		retention = a.appCfg.Global.MaxLogRetention
	}

	logDir := filepath.Join(a.baseDir, "logs")
	files, err := os.ReadDir(logDir)
	if err != nil {
		return
	}

	now := time.Now()
	cutoffDate := now.AddDate(0, 0, -retention)

	// 清理格式為 *-[YYYY-MM-DD].log 的日誌檔案
	for _, file := range files {
		if file.IsDir() {
			continue
		}
		name := file.Name()
		if !strings.HasSuffix(name, ".log") {
			continue
		}

		dotLog := strings.LastIndex(name, ".log")
		// 確保檔名長度足夠，且日期前一個字元必須為 "-"
		if dotLog < 11 || name[dotLog-11] != '-' {
			continue
		}

		dateStr := name[dotLog-10 : dotLog]
		fileDate, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			continue
		}

		// 如果檔案的日期在截止日期之前，則刪除 it
		if fileDate.Before(cutoffDate) {
			filePath := filepath.Join(logDir, name)
			_ = os.Remove(filePath)
			a.handleLog("system", i18n.Tfmt("ℹ️ 已自動刪除過期日誌檔: %s", name))
		}
	}
}

// parseProjectFromRuntimeMsg 從 runtime log 訊息中解析專案名稱
func parseProjectFromRuntimeMsg(msg string) string {
	if start := strings.Index(msg, "["); start >= 0 {
		if end := strings.Index(msg[start:], "]"); end > 1 {
			bracketContent := msg[start+1 : start+end]
			if pStart := strings.Index(bracketContent, "("); pStart >= 0 {
				if pEnd := strings.Index(bracketContent[pStart:], ")"); pEnd > 1 {
					return bracketContent[pStart+1 : pStart+pEnd]
				}
			}
			if !strings.Contains(bracketContent, ":") {
				return bracketContent
			}
		}
	}
	return ""
}

// handleLog 處理常規日誌（寫入檔案並推送至前端）
func (a *App) handleLog(category string, msg string) {
	now := time.Now()
	timeStr := now.Format("15:04:05")
	newText := fmt.Sprintf("[%s] %s\n", timeStr, msg)

	catKey := strings.ToLower(category)

	var projectName string
	if catKey == "node" || catKey == "runtime" {
		projectName = parseProjectFromRuntimeMsg(msg)
	}

	// 1. 推送到 Wails 前端 (前端 React 會監聽 "log" 事件)
	a.emitEvent("log", map[string]interface{}{
		"category":    catKey,
		"message":     msg,
		"time":        timeStr,
		"projectName": projectName,
	})

	// 2. 寫入硬碟日誌檔
	if catKey == "node" || catKey == "runtime" {
		projectName := parseProjectFromRuntimeMsg(msg)
		if projectName != "" {
			if w := a.getRuntimeLogWriter(projectName); w != nil {
				w.Write([]byte(newText))
			}
		}
	} else {
		// 按系統分類分別寫入對應的 wincmp-分類-日期.log 檔案
		if w := a.getCategoryLogWriter(catKey); w != nil {
			w.Write([]byte(newText))
		} else if a.appLogWriter != nil {
			// 兜底降級寫入通用 wincmp-日期.log
			a.appLogWriter.Write([]byte(newText))
		}
	}
}

// handleErrorLog 處理錯誤日誌（寫入檔案並推送至前端）
func (a *App) handleErrorLog(category string, contextMsg string, err error) {
	if err == nil {
		return
	}

	// 格式化輸出
	uiMsg := fmt.Sprintf("❌ %s: %v", contextMsg, err)
	a.handleLog(category, uiMsg)

	now := time.Now()
	dateStr := now.Format("2006-01-02")
	timeStr := now.Format("15:04:05")
	detailMsg := fmt.Sprintf("[%s] [%s] %s: %+v\n", timeStr, category, contextMsg, err)

	retention := 30
	if a.appCfg != nil && a.appCfg.Global.MaxLogRetention > 0 {
		retention = a.appCfg.Global.MaxLogRetention
	}

	// 使用快取管理每日錯誤日誌寫入器
	val, _ := a.errorLogCache.LoadOrStore(dateStr, &lumberjack.Logger{
		Filename:   filepath.Join(a.baseDir, "logs", fmt.Sprintf("error-%s.log", dateStr)),
		MaxSize:    10,
		MaxBackups: 0,
		MaxAge:     retention,
		Compress:   true,
	})
	l := val.(*lumberjack.Logger)
	l.Write([]byte(detailMsg))
}

// startResourceMonitoring 定時（每 2 秒）取得系統 CPU 與記憶體資訊並推送到前端
func (a *App) startResourceMonitoring() {
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				if a.ctx == nil {
					return
				}

				a.windowHiddenMu.RLock()
				hidden := a.windowHidden
				a.windowHiddenMu.RUnlock()
				if hidden {
					continue
				}

				var cpu float64 = 0.0
				var mem uint64 = 0
				if a.resMonitor != nil {
					cpu, mem = a.resMonitor.GetCPUAndRAM()
				}

				a.emitEvent("resource_usage", map[string]interface{}{
					"cpu":    cpu,
					"memory": mem,
				})
			}
		}
	}()
}

// closeDBPool 關閉 MariaDB 連線池
func (a *App) closeDBPool() {
	a.dbPoolMu.Lock()
	defer a.dbPoolMu.Unlock()
	if a.dbPool != nil {
		a.dbPool.Close()
		a.dbPool = nil
		a.dbPoolDSN = ""
	}
}

// saveLastServiceState 擷取當前所有服務狀態並寫入設定檔
func (a *App) saveLastServiceState() {
	if a.captureReadOnly {
		return
	}
	a.saveStateMu.Lock()
	defer a.saveStateMu.Unlock()

	if a.appCfg == nil {
		return
	}

	a.appCfg.Global.LastServiceState.Caddy = a.procMgr.IsRunning("caddy")

	mariadbRunning := false
	if a.scanRes != nil {
		if a.appCfg.Global.MariaDBExternal {
			mariadbRunning = a.procMgr.IsRunning(process.MariaDBExternalServiceKey)
		} else {
			for _, info := range a.scanRes.MariaDBList {
				if a.procMgr.IsRunning(process.MariaDBServiceKey(info.Version)) {
					mariadbRunning = true
					break
				}
			}
		}
	}
	a.appCfg.Global.LastServiceState.MariaDB = mariadbRunning

	a.appCfg.Global.LastServiceState.Mailpit = a.procMgr.IsRunning(process.MailpitServiceKey())
	a.appCfg.Global.LastServiceState.Redis = a.procMgr.IsRunning(process.RedisServiceKey())

	if a.appCfg.Global.LastServiceState.PHP == nil {
		a.appCfg.Global.LastServiceState.PHP = make(map[string]bool)
	}
	if a.scanRes != nil {
		for _, p := range a.scanRes.PHPList {
			a.appCfg.Global.LastServiceState.PHP[p.Version] = a.procMgr.IsRunning(process.PHPServiceKey(p.Version))
		}
	}

	cfgPath := filepath.Join(a.baseDir, "conf", "wincmp.json")
	if err := a.appCfg.Save(cfgPath); err != nil {
		a.handleErrorLog("system", i18n.T("無法儲存服務狀態至設定檔"), err)
	}
}

// ensureScanResult 安全取得並快取掃描結果，避免 startup 與前端初始化同時掃描磁碟
func (a *App) ensureScanResult() (*scanner.ScanResult, error) {
	a.scanMu.Lock()
	defer a.scanMu.Unlock()

	if a.scanRes != nil {
		return a.scanRes, nil
	}
	res, err := scanner.ScanBinDir(a.baseDir)
	if err != nil {
		return nil, err
	}
	a.scanRes = res
	return res, nil
}

// hasAnyLastServiceToRestore 檢查設定檔是否有任何需要於啟動時恢復的服務
func (a *App) hasAnyLastServiceToRestore() bool {
	if a.appCfg == nil || !a.appCfg.Global.RestoreLastState {
		return false
	}
	last := a.appCfg.Global.LastServiceState
	if last.Caddy || last.MariaDB || last.Mailpit || last.Redis {
		return true
	}
	for _, enabled := range last.PHP {
		if enabled {
			return true
		}
	}
	return false
}

// initRestorePendingState 在載入設定後立即預標記即將自動恢復的服務鍵值，消除啟動初期的按鈕閃爍
func (a *App) initRestorePendingState() {
	if !a.hasAnyLastServiceToRestore() {
		return
	}
	last := a.appCfg.Global.LastServiceState
	a.restoringMu.Lock()
	a.restorePending = true
	a.restoringServices = make(map[string]bool)
	if last.Caddy {
		a.restoringServices["caddy"] = true
	}
	if last.Mailpit {
		a.restoringServices[process.MailpitServiceKey()] = true
	}
	if last.Redis {
		a.restoringServices[process.RedisServiceKey()] = true
	}
	for ver, enabled := range last.PHP {
		if enabled {
			a.restoringServices[process.PHPServiceKey(ver)] = true
		}
	}
	a.restoringMu.Unlock()
}

// finishRestoringService 在單一服務完成自動啟動（或失敗）後移除其恢復中標記
func (a *App) finishRestoringService(serviceKey string) {
	a.restoringMu.Lock()
	delete(a.restoringServices, serviceKey)
	a.restoringMu.Unlock()
}

// clearRestoringState 清除全部恢復中狀態標記
func (a *App) clearRestoringState() {
	a.restoringMu.Lock()
	a.restorePending = false
	a.restoringServices = make(map[string]bool)
	a.restoringMu.Unlock()
}

// restoreLastState 根據上次關閉時的服務狀態進行並行恢復，並於各服務就緒時即時推播狀態
func (a *App) restoreLastState() {
	if a.appCfg == nil || a.scanRes == nil || !a.appCfg.Global.RestoreLastState {
		a.clearRestoringState()
		a.emitServicesStatusChanged()
		return
	}

	last := a.appCfg.Global.LastServiceState
	scanRes := a.scanRes

	// 建立本次實際要恢復的精確服務鍵值清單（對應掃描到的實際版本）
	restoring := make(map[string]bool)
	if last.Caddy && len(scanRes.CaddyList) > 0 {
		restoring["caddy"] = true
	}
	var mariadbKey string
	if last.MariaDB && len(scanRes.MariaDBList) > 0 {
		mariadbKey = process.MariaDBServiceKey(scanRes.MariaDBList[0].Version)
		if a.appCfg.Global.MariaDBExternal {
			mariadbKey = process.MariaDBExternalServiceKey
		}
		restoring[mariadbKey] = true
	}
	if last.Mailpit && len(scanRes.MailpitList) > 0 {
		restoring[process.MailpitServiceKey()] = true
	}
	var phpTargets []scanner.PHPVersionInfo
	if last.PHP != nil {
		for _, info := range scanRes.PHPList {
			if last.PHP[info.Version] {
				restoring[process.PHPServiceKey(info.Version)] = true
				phpTargets = append(phpTargets, info)
			}
		}
	}
	if last.Redis && len(scanRes.RedisList) > 0 {
		restoring[process.RedisServiceKey()] = true
	}

	a.restoringMu.Lock()
	a.restorePending = false
	a.restoringServices = restoring
	a.restoringMu.Unlock()
	a.emitServicesStatusChanged()

	if len(restoring) == 0 {
		return
	}

	var wg sync.WaitGroup

	// 1. Caddy
	if restoring["caddy"] {
		info := scanRes.CaddyList[0]
		wg.Add(1)
		go func() {
			defer func() {
				a.finishRestoringService("caddy")
				a.emitServicesStatusChanged()
				wg.Done()
			}()
			a.handleLog("system", i18n.T("自動啟動上次執行的服務: Caddy"))
			a.checkSSLCerts()
			if err := a.generateCaddyfiles(); err == nil {
				if err := a.procMgr.StartCaddy(info.Version, info.ExePath); err != nil {
					a.handleErrorLog("caddy", "自動啟動 Caddy 失敗", err)
				} else {
					a.triggerHostsUpdate()
				}
			} else {
				a.handleErrorLog("caddy", "自動啟動 Caddy 失敗（無法產生設定檔）", err)
			}
		}()
	}

	// 2. MariaDB
	if mariadbKey != "" && restoring[mariadbKey] {
		info := scanRes.MariaDBList[0]
		wg.Add(1)
		go func() {
			defer func() {
				a.finishRestoringService(mariadbKey)
				a.emitServicesStatusChanged()
				wg.Done()
			}()
			a.handleLog("system", i18n.T("自動啟動上次執行的服務: MariaDB"))
			done, errCh := a.procMgr.StartMariaDBAsync(
				info.Version,
				a.appCfg.Global.MariaDBExternal,
				a.appCfg.Global.MariaDBBasedir,
				a.appCfg.Global.MariaDBDatadir,
				a.appCfg.Global.MariaDBType,
				a.appCfg.Global.MariaDBPort,
			)
			<-done
			if err := <-errCh; err != nil {
				a.handleErrorLog("mariadb", "自動啟動 MariaDB 失敗", err)
			}
		}()
	}

	// 3. Mailpit
	if mpKey := process.MailpitServiceKey(); restoring[mpKey] {
		mpInfo := scanRes.MailpitList[0]
		mpSmtp := 1025
		mpHttp := 8025
		if a.appCfg.Global.MailpitSMTPPort > 0 {
			mpSmtp = a.appCfg.Global.MailpitSMTPPort
		}
		if a.appCfg.Global.MailpitHTTPPort > 0 {
			mpHttp = a.appCfg.Global.MailpitHTTPPort
		}
		wg.Add(1)
		go func() {
			defer func() {
				a.finishRestoringService(mpKey)
				a.emitServicesStatusChanged()
				wg.Done()
			}()
			a.handleLog("system", i18n.T("自動啟動上次執行的服務: Mailpit"))
			if err := a.procMgr.StartMailpit(mpInfo.Version, mpInfo.ExePath, mpSmtp, mpHttp, a.appCfg.Global.MailpitUseDB); err != nil {
				a.handleErrorLog("mailpit", "自動啟動 Mailpit 失敗", err)
			}
		}()
	}

	// 4. PHP-CGI（各版本並行啟動，使用值複製避免並發讀寫 ScanResult）
	for _, phpInfo := range phpTargets {
		info := phpInfo
		phpKey := process.PHPServiceKey(info.Version)
		count := a.appCfg.Global.PHP.ProcessesPerVersion
		if c, ok := a.appCfg.Global.PHP.Processes[info.MajorMin]; ok {
			count = c
		}
		info.PortCount = count

		wg.Add(1)
		go func() {
			defer func() {
				a.finishRestoringService(phpKey)
				a.emitServicesStatusChanged()
				wg.Done()
			}()
			a.handleLog("system", i18n.Tfmt("自動啟動上次執行的服務: PHP-CGI %s", info.Version))
			if err := a.procMgr.StartPHPCGI(info); err != nil {
				a.handleErrorLog("php", fmt.Sprintf("自動啟動 PHP-CGI %s 失敗", info.Version), err)
			}
		}()
	}

	// 5. Redis
	if redisKey := process.RedisServiceKey(); restoring[redisKey] {
		redisInfo := scanRes.RedisList[0]
		redisPort := a.appCfg.Global.RedisPort
		if redisPort <= 0 {
			redisPort = 6379
		}
		wg.Add(1)
		go func() {
			defer func() {
				a.finishRestoringService(redisKey)
				a.emitServicesStatusChanged()
				wg.Done()
			}()
			a.handleLog("system", i18n.T("自動啟動上次執行的服務: Redis"))
			if err := a.procMgr.StartRedis(redisInfo.Version, redisInfo.ExePath, redisPort); err != nil {
				a.handleErrorLog("redis", "自動啟動 Redis 失敗", err)
			}
		}()
	}

	wg.Wait()
	a.clearRestoringState()
	a.emitServicesStatusChanged()
}

// reconcilePHPRestoreState 校正 PHP 的「上次執行狀態」。
// 目錄已不存在、或已被較新 patch 取代（掃描結果的 SkippedPHP）的版本不再列入自動啟動，
// 並終止仍殘留在該目錄下的 php-cgi：這些版本在 UI 上已無卡片，
// 若繼續執行就會變成使用者看不到、也停不掉的幽靈行程。
func (a *App) reconcilePHPRestoreState() {
	if a.scanRes == nil || a.appCfg == nil || a.appCfg.Global.LastServiceState.PHP == nil {
		return
	}

	active := make(map[string]bool, len(a.scanRes.PHPList))
	for _, p := range a.scanRes.PHPList {
		active[p.Version] = true
	}

	a.saveStateMu.Lock()
	var stoppedVersions []string
	for version := range a.appCfg.Global.LastServiceState.PHP {
		if active[version] {
			continue
		}
		delete(a.appCfg.Global.LastServiceState.PHP, version)
		stoppedVersions = append(stoppedVersions, version)
	}
	if len(stoppedVersions) > 0 {
		_ = a.appCfg.Save(filepath.Join(a.baseDir, "conf", "wincmp.json"))
	}
	a.saveStateMu.Unlock()

	for _, version := range stoppedVersions {
		a.stopPHPProcessesInDir(version)
	}
}

// stopPHPProcessesInDir 停止指定 PHP 版本：先停面板追蹤的服務，再清掉目錄下未被追蹤的 php-cgi。
func (a *App) stopPHPProcessesInDir(version string) {
	if a.procMgr != nil {
		_ = a.procMgr.StopPHPCGI(version)
	}

	dir := filepath.Join(a.baseDir, "bin", "php", "php-"+version)
	pids, err := process.TerminateProcessesInDir(dir, 2*time.Second, "php-cgi.exe")
	if err != nil {
		a.handleErrorLog("php", i18n.Tfmt("終止殘留 PHP-CGI 行程失敗: %s", version), err)
		return
	}
	if len(pids) > 0 {
		a.handleLog("php", i18n.Tfmt("已終止 %d 個殘留 PHP-CGI 行程: %v", len(pids), pids))
	}
}

// defaultUpdateCheckHours 自動檢查版本更新的預設間隔（小時）
const defaultUpdateCheckHours = 6

// updateCheckIntervalSec 依設定取得檢查間隔秒數
func (a *App) updateCheckIntervalSec() int64 {
	hours := defaultUpdateCheckHours
	if a.appCfg != nil && a.appCfg.Global.AutoCheckUpdateHours > 0 {
		hours = a.appCfg.Global.AutoCheckUpdateHours
	}
	return int64(hours) * 3600
}

// shouldCheckUpdate 判斷是否需要執行更新檢查
func (a *App) shouldCheckUpdate() bool {
	if a.appCfg == nil || !a.appCfg.Global.AutoCheckUpdate {
		return false
	}
	now := time.Now().Unix()
	return now-a.appCfg.Global.LastCheckUpdateTime >= a.updateCheckIntervalSec()
}

// startUpdateCheckTimer 定時檢查更新：依設定間隔輪詢（未達間隔則沿用快取狀態）
func (a *App) startUpdateCheckTimer() {
	if a.captureReadOnly {
		return
	}
	// 啟動 5 秒後依間隔條件檢查，未達間隔則直接沿用已持久化之快取
	time.Sleep(5 * time.Second)
	if a.shouldCheckUpdate() {
		a.performUpdateCheck()
	}

	// 每 1 小時輪詢一次，符合間隔條件才觸發
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			if a.shouldCheckUpdate() {
				a.performUpdateCheck()
			}
		}
	}
}

// snapshotUpdateCheckResult 讀取目前設定中的更新檢查標記（供更新回滾還原用）
func (a *App) snapshotUpdateCheckResult() (bool, string, int64) {
	a.saveStateMu.Lock()
	defer a.saveStateMu.Unlock()
	if a.appCfg == nil {
		return false, "", 0
	}
	return a.appCfg.Global.HasUpdateAvailable, a.appCfg.Global.LatestUpdateVersion, a.appCfg.Global.LastCheckUpdateTime
}

// persistUpdateCheckResult 寫入檢查結果到設定檔
func (a *App) persistUpdateCheckResult(hasUpdate bool, latestVersion string) {
	a.restoreUpdateCheckResult(hasUpdate, latestVersion, time.Now().Unix())
}

// restoreUpdateCheckResult 將指定的更新檢查狀態與時間戳記寫回設定檔
func (a *App) restoreUpdateCheckResult(hasUpdate bool, latestVersion string, checkTime int64) {
	if a.captureReadOnly {
		return
	}
	a.saveStateMu.Lock()
	defer a.saveStateMu.Unlock()
	if a.appCfg == nil {
		return
	}
	a.appCfg.Global.LastCheckUpdateTime = checkTime
	a.appCfg.Global.HasUpdateAvailable = hasUpdate
	if hasUpdate {
		a.appCfg.Global.LatestUpdateVersion = latestVersion
	} else {
		a.appCfg.Global.LatestUpdateVersion = ""
	}
	cfgPath := filepath.Join(a.baseDir, "conf", "wincmp.json")
	if err := a.appCfg.Save(cfgPath); err != nil {
		a.handleErrorLog("system", "儲存更新檢查時間失敗", err)
	}
}

// emitUpdateAvailable 推送新版本可用事件
func (a *App) emitUpdateAvailable(latestVersion, releaseNotes, publishedAt, downloadURL, assetType string) {
	a.emitEvent("update_available", map[string]interface{}{
		"latest_version": latestVersion,
		"release_notes":  releaseNotes,
		"published_at":   publishedAt,
		"download_url":   downloadURL,
		"asset_type":     assetType,
	})
}

// performUpdateCheck 執行單次更新檢查並推送事件
func (a *App) performUpdateCheck() {
	if a.appCfg == nil || !a.appCfg.Global.AutoCheckUpdate {
		return
	}

	info, err := updater.CheckNewVersionOpt(AppVersion, true)
	if err != nil {
		a.handleErrorLog("system", "定時檢查版本更新失敗", err)
		// 網路失敗時仍保留既有紅點狀態並重新推送
		if a.appCfg.Global.HasUpdateAvailable {
			a.emitUpdateAvailable(
				a.appCfg.Global.LatestUpdateVersion,
				"", "", "", "",
			)
		}
		return
	}

	a.persistUpdateCheckResult(info.HasUpdate, info.LatestVersion)

	a.emitEvent("update_status", map[string]interface{}{
		"has_update": info.HasUpdate,
	})

	if info.HasUpdate {
		a.handleLog("system", i18n.Tfmt("🔍 定時檢查發現新版本: %s", info.LatestVersion))
		a.emitUpdateAvailable(
			info.LatestVersion,
			info.ReleaseNotes,
			info.PublishedAt,
			info.DownloadURL,
			info.AssetType,
		)
	}
}
