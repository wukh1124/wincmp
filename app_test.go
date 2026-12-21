package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"


	"gopkg.in/natefinch/lumberjack.v2"
	"wincmp/internal/config"
	"wincmp/internal/scanner"
)

func TestCleanExpiredLogs(t *testing.T) {
	// 1. 建立測試用的臨時目錄
	tempDir, err := os.MkdirTemp("", "wincmp_log_test")
	if err != nil {
		t.Fatalf("無法建立臨時目錄: %v", err)
	}
	defer os.RemoveAll(tempDir)

	logDir := filepath.Join(tempDir, "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatalf("無法建立 logs 目錄: %v", err)
	}

	// 2. 準備測試檔案名稱
	now := time.Now()
	expiredDateStr := now.AddDate(0, 0, -10).Format("2006-01-02") // 10 天前 (過期)
	validDateStr := now.AddDate(0, 0, -2).Format("2006-01-02")    // 2 天前 (未過期)

	testFiles := []struct {
		name      string
		shouldKeep bool
	}{
		// 系統日誌 (過期/未過期)
		{fmt.Sprintf("wincmp-caddy-%s.log", expiredDateStr), false},
		{fmt.Sprintf("wincmp-caddy-%s.log", validDateStr), true},
		// 錯誤日誌 (過期/未過期)
		{fmt.Sprintf("error-%s.log", expiredDateStr), false},
		{fmt.Sprintf("error-%s.log", validDateStr), true},
		// 專案日誌 (過期/未過期)
		{fmt.Sprintf("runtime-astro-sample-%s.log", expiredDateStr), false},
		{fmt.Sprintf("runtime-astro-sample-%s.log", validDateStr), true},
		// 一般日誌檔 (不符日期格式)
		{"access.log", true},
		{"caddy.log", true},
		// 其他檔案
		{"readme.txt", true},
		{"wincmp-invalid-date.log", true},
	}

	for _, tf := range testFiles {
		filePath := filepath.Join(logDir, tf.name)
		if err := os.WriteFile(filePath, []byte("test log content"), 0644); err != nil {
			t.Fatalf("無法建立測試檔案 %s: %v", tf.name, err)
		}
	}

	// 3. 建立 App 實例並執行 cleanExpiredLogs
	app := &App{
		baseDir: tempDir,
		appCfg: &config.WincmpConfig{
			Global: config.GlobalConfig{
				MaxLogRetention: 7, // 保存 7 天
			},
		},
		runtimeLogWriters: make(map[string]*lumberjack.Logger),
	}

	app.cleanExpiredLogs()

	// 4. 驗證檔案是否被正確刪除或保留
	for _, tf := range testFiles {
		filePath := filepath.Join(logDir, tf.name)
		_, err := os.Stat(filePath)
		exists := err == nil

		if tf.shouldKeep && !exists {
			t.Errorf("檔案 %s 應該要被保留，但它被刪除了", tf.name)
		}
		if !tf.shouldKeep && exists {
			t.Errorf("檔案 %s 已經過期，但它沒有被刪除", tf.name)
		}
	}
}

func TestNewAppBaseDir(t *testing.T) {
	app := NewApp()
	if app.baseDir == "" {
		t.Errorf("NewApp() 的 baseDir 不應為空")
	}
}

func TestOpenFolderAndShowInExplorerValidation(t *testing.T) {
	app := NewApp()

	// 1. 測試空路徑
	if err := app.OpenFolder(""); err == nil {
		t.Errorf("OpenFolder(\"\") 應該要報錯")
	}
	if err := app.ShowInExplorer(""); err == nil {
		t.Errorf("ShowInExplorer(\"\") 應該要報錯")
	}

	// 2. 測試完全不存在的路徑
	nonExistent := filepath.Join(os.TempDir(), "non_existent_dir_123456789", "file.log")
	if err := app.OpenFolder(nonExistent); err == nil {
		t.Errorf("OpenFolder 不存在的目錄應該報錯")
	}
	if err := app.ShowInExplorer(nonExistent); err == nil {
		t.Errorf("ShowInExplorer 不存在的父目錄檔案應該報錯")
	}

	// 3. 測試目標檔案不存在但父目錄存在時，ShowInExplorer 能否安全降級到父目錄
	tempDir, err := os.MkdirTemp("", "wincmp_show_test_*")
	if err != nil {
		t.Fatalf("無法建立臨時目錄: %v", err)
	}
	defer os.RemoveAll(tempDir)

	nonExistentFileInValidDir := filepath.Join(tempDir, "missing.log")
	// 該檔案不存在，但父目錄存在，ShowInExplorer 應能降級開啟父目錄（透過 ShellExecute 不報錯）
	if err := app.ShowInExplorer(nonExistentFileInValidDir); err != nil {
		t.Errorf("ShowInExplorer 對於父目錄存在的缺失檔案應安全降級，但回傳錯誤: %v", err)
	}
}

func TestEnsureBaseDocumentation(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "wincmp_doc_test_*")
	if err != nil {
		t.Fatalf("無法建立臨時目錄: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// 1. 首次呼叫：應自動生成 4 個核心文件
	EnsureBaseDocumentation(tempDir)

	expectedFiles := []string{
		"LICENSE",
		"THIRD-PARTY-NOTICES.md",
		"readme_zh.md",
		"readme.md",
	}

	for _, name := range expectedFiles {
		p := filepath.Join(tempDir, name)
		fi, statErr := os.Stat(p)
		if statErr != nil {
			t.Errorf("預期應生成文件 %s，但未找到: %v", name, statErr)
			continue
		}
		if fi.Size() == 0 {
			t.Errorf("生成的文件 %s 內容不應為空", name)
		}
	}

	// 2. 測試冪等性：修改其中一個檔案，再次呼叫不應被覆蓋
	customNotice := filepath.Join(tempDir, "THIRD-PARTY-NOTICES.md")
	customContent := []byte("custom user notice")
	if err := os.WriteFile(customNotice, customContent, 0644); err != nil {
		t.Fatalf("無法寫入自訂內容: %v", err)
	}

	EnsureBaseDocumentation(tempDir)

	readBack, err := os.ReadFile(customNotice)
	if err != nil {
		t.Fatalf("無法讀取自訂檔案: %v", err)
	}
	if string(readBack) != "custom user notice" {
		t.Errorf("EnsureBaseDocumentation 不應覆蓋已存在的使用者檔案")
	}
}

// TestReconcilePHPRestoreState 驗證已被取代或目錄已消失的 PHP 版本不會再被自動啟動。
func TestReconcilePHPRestoreState(t *testing.T) {
	baseDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(baseDir, "conf"), 0755); err != nil {
		t.Fatalf("建立 conf 目錄失敗: %v", err)
	}

	cfg := &config.WincmpConfig{}
	cfg.Global.LastServiceState.PHP = map[string]bool{
		"8.3.33": true, // 已被 8.3.36 取代
		"8.3.36": true, // 現行版本
		"7.4.33": true, // 目錄已不存在
	}

	app := &App{
		baseDir: baseDir,
		appCfg:  cfg,
		scanRes: &scanner.ScanResult{
			PHPList:    []scanner.PHPVersionInfo{{Version: "8.3.36"}},
			SkippedPHP: []string{"8.3.33"},
		},
	}

	app.reconcilePHPRestoreState()

	if !cfg.Global.LastServiceState.PHP["8.3.36"] {
		t.Error("現行版本的還原狀態應被保留")
	}
	if _, ok := cfg.Global.LastServiceState.PHP["8.3.33"]; ok {
		t.Error("已被取代的版本不應留在還原狀態中")
	}
	if _, ok := cfg.Global.LastServiceState.PHP["7.4.33"]; ok {
		t.Error("目錄已不存在的版本不應留在還原狀態中")
	}
}

// TestSaveConfigPreservesLastServiceStateAndUpdateFlags 驗證前端傳入舊設定快照時，
// SaveConfig 不會覆蓋後端維護的服務運行狀態與更新檢查標記。
func TestSaveConfigPreservesLastServiceStateAndUpdateFlags(t *testing.T) {
	baseDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(baseDir, "conf"), 0755); err != nil {
		t.Fatalf("建立 conf 目錄失敗: %v", err)
	}

	app := &App{
		baseDir: baseDir,
		appCfg: &config.WincmpConfig{
			Global: config.GlobalConfig{
				DefaultWWW:           "www",
				Language:             "zh-TW",
				Theme:                "sketch",
				FontSize:             "large",
				TerminalShell:        "powershell.exe",
				RestoreLastState:     true,
				LastCheckUpdateTime:  1700000000,
				HasUpdateAvailable:   true,
				LatestUpdateVersion:  "v2.1.11",
				LastServiceState: config.LastServiceState{
					Caddy: true,
					PHP:   map[string]bool{"7.3.33": true},
				},
			},
		},
	}

	// 模擬前端持有啟動服務前的舊快照，僅修改 DefaultWWW 後呼叫 SaveConfig
	staleFrontendCfg := &config.WincmpConfig{
		Global: config.GlobalConfig{
			DefaultWWW:       "D:/sites",
			Language:         "zh-TW",
			Theme:            "sketch",
			FontSize:         "large",
			TerminalShell:    "powershell.exe",
			RestoreLastState: true,
			LastServiceState: config.LastServiceState{
				Caddy: false,
				PHP:   map[string]bool{"7.3.33": false},
			},
		},
	}

	if err := app.SaveConfig(staleFrontendCfg); err != nil {
		t.Fatalf("SaveConfig 失敗: %v", err)
	}

	if app.appCfg.Global.DefaultWWW != "D:/sites" {
		t.Errorf("使用者修改的 DefaultWWW 未套用，實際為 %q", app.appCfg.Global.DefaultWWW)
	}
	if !app.appCfg.Global.LastServiceState.Caddy || !app.appCfg.Global.LastServiceState.PHP["7.3.33"] {
		t.Errorf("SaveConfig 不應洗掉既有 LastServiceState: %+v", app.appCfg.Global.LastServiceState)
	}
	if !app.appCfg.Global.HasUpdateAvailable || app.appCfg.Global.LatestUpdateVersion != "v2.1.11" || app.appCfg.Global.LastCheckUpdateTime != 1700000000 {
		t.Errorf("SaveConfig 不應洗掉更新檢查標記: %+v", app.appCfg.Global)
	}

	// 確認寫回磁碟後重新 Load 也一致保留
	reloaded, err := config.Load(filepath.Join(baseDir, "conf", "wincmp.json"))
	if err != nil {
		t.Fatalf("重新載入設定檔失敗: %v", err)
	}
	if !reloaded.Global.LastServiceState.PHP["7.3.33"] {
		t.Errorf("磁碟上的 PHP 7.3.33 運行狀態應被保留，實際為 %+v", reloaded.Global.LastServiceState.PHP)
	}
}

// TestUpdateCheckResultSnapshotAndRestore 驗證更新重啟失敗回滾時可正確還原更新提示標記。
func TestUpdateCheckResultSnapshotAndRestore(t *testing.T) {
	baseDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(baseDir, "conf"), 0755); err != nil {
		t.Fatalf("建立 conf 目錄失敗: %v", err)
	}

	app := &App{
		baseDir: baseDir,
		appCfg: &config.WincmpConfig{
			Global: config.GlobalConfig{
				LastCheckUpdateTime: 1700000123,
				HasUpdateAvailable:  true,
				LatestUpdateVersion: "v2.1.11",
			},
		},
	}

	hasUpdate, latestVer, checkTime := app.snapshotUpdateCheckResult()
	app.persistUpdateCheckResult(false, "")
	if app.appCfg.Global.HasUpdateAvailable || app.appCfg.Global.LatestUpdateVersion != "" {
		t.Fatal("persistUpdateCheckResult(false, \"\") 應清除更新標記")
	}

	app.restoreUpdateCheckResult(hasUpdate, latestVer, checkTime)
	if !app.appCfg.Global.HasUpdateAvailable || app.appCfg.Global.LatestUpdateVersion != "v2.1.11" || app.appCfg.Global.LastCheckUpdateTime != 1700000123 {
		t.Errorf("restoreUpdateCheckResult 應完整還原狀態，實際為 %+v", app.appCfg.Global)
	}
}

// TestRestorePendingAndServicesSnapshot 驗證啟動預標記與服務狀態快照的一致性。
func TestRestorePendingAndServicesSnapshot(t *testing.T) {
	app := &App{
		appCfg: &config.WincmpConfig{
			Global: config.GlobalConfig{
				RestoreLastState: true,
				LastServiceState: config.LastServiceState{
					Caddy:   true,
					MariaDB: true,
					Mailpit: false,
					Redis:   true,
					PHP: map[string]bool{
						"8.3.36": true,
						"8.2.28": false,
					},
				},
			},
		},
		restoringServices: make(map[string]bool),
	}

	app.initRestorePendingState()
	snap := app.GetServicesStateSnapshot()

	if !snap.RestorePending {
		t.Fatal("啟用 RestoreLastState 且有待恢復服務時，RestorePending 應為 true")
	}
	if !snap.Restoring["caddy"] || !snap.Restoring["redis"] || !snap.Restoring["php-8.3.36"] {
		t.Errorf("預標記應包含 caddy, redis 與 php-8.3.36，實際為 %+v", snap.Restoring)
	}
	if snap.Restoring["mailpit"] || snap.Restoring["php-8.2.28"] {
		t.Errorf("未啟用的服務不應進入預標記: %+v", snap.Restoring)
	}

	app.finishRestoringService("caddy")
	snapAfterFinish := app.GetServicesStateSnapshot()
	if snapAfterFinish.Restoring["caddy"] {
		t.Error("finishRestoringService 後 caddy 標記應被移除")
	}

	// 當 RestoreLastState 關閉時呼叫 restoreLastState 應清除殘留待恢復標記
	app.appCfg.Global.RestoreLastState = false
	app.scanRes = &scanner.ScanResult{}
	app.restoreLastState()

	snapCleared := app.GetServicesStateSnapshot()
	if snapCleared.RestorePending || len(snapCleared.Restoring) != 0 {
		t.Errorf("RestoreLastState 關閉後 restoreLastState 應清除待恢復狀態，實際為 %+v", snapCleared)
	}
}

// TestRemoveStaleDependencyVersion 驗證跨依賴舊版本安全清理：白名單、防路徑穿越、保留跨 Major 版本與正常刪除。
func TestRemoveStaleDependencyVersion(t *testing.T) {
	baseDir := t.TempDir()
	mustWrite := func(rel string) {
		t.Helper()
		full := filepath.Join(baseDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("建立目錄失敗: %v", err)
		}
		if err := os.WriteFile(full, []byte("stub"), 0755); err != nil {
			t.Fatalf("寫入檔案失敗: %v", err)
		}
	}

	mustWrite("bin/composer/composer-1.10.27/composer.phar")
	mustWrite("bin/composer/composer-2.11.2/composer.phar")
	mustWrite("bin/composer/composer-2.11.4/composer.phar")
	mustWrite("bin/mariadb/mariadb-11.4.13/bin/mariadbd.exe")
	mustWrite("bin/mariadb/mariadb-11.4.14/bin/mariadbd.exe")

	app := &App{baseDir: baseDir}
	t.Cleanup(func() {
		app.runtimeLogMu.Lock()
		for _, w := range app.runtimeLogWriters {
			_ = w.Close()
		}
		app.runtimeLogMu.Unlock()
	})

	// 1. 拒絕未在白名單的依賴類型與異常版本格式
	if err := app.RemoveStaleDependencyVersion("unknown", "1.0.0"); err == nil {
		t.Error("預期拒絕未在白名單的依賴類型")
	}
	if err := app.RemoveStaleDependencyVersion("composer", "../2.11.2"); err == nil {
		t.Error("預期拒絕包含路徑穿越字元的版本號")
	}

	// 2. 拒絕刪除跨 Major 共存的 composer 1.10.27 與最新 2.11.4
	if err := app.RemoveStaleDependencyVersion("composer", "1.10.27"); err == nil {
		t.Error("預期拒絕刪除跨 Major 共存的 composer 1.10.27")
	}
	if err := app.RemoveStaleDependencyVersion("composer", "2.11.4"); err == nil {
		t.Error("預期拒絕刪除使用中的最新版本 composer 2.11.4")
	}

	// 3. 允許刪除同 Major 舊版 composer 2.11.2 與同分支舊版 mariadb 11.4.13
	if err := app.RemoveStaleDependencyVersion("composer", "2.11.2"); err != nil {
		t.Fatalf("預期可清理 composer 2.11.2，卻失敗: %v", err)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "bin", "composer", "composer-2.11.2")); !os.IsNotExist(err) {
		t.Error("composer-2.11.2 目錄應已被刪除")
	}
	if _, err := os.Stat(filepath.Join(baseDir, "bin", "composer", "composer-1.10.27")); err != nil {
		t.Error("composer-1.10.27 目錄應被保留")
	}

	if err := app.RemoveStaleDependencyVersion("mariadb", "11.4.13"); err != nil {
		t.Fatalf("預期可清理 mariadb 11.4.13，卻失敗: %v", err)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "bin", "mariadb", "mariadb-11.4.13")); !os.IsNotExist(err) {
		t.Error("mariadb-11.4.13 目錄應已被刪除")
	}
	if _, err := os.Stat(filepath.Join(baseDir, "bin", "mariadb", "mariadb-11.4.14")); err != nil {
		t.Error("mariadb-11.4.14 目錄應被保留")
	}
}

func TestResolveRuntimeBaseDir(t *testing.T) {
	t.Run("WINCMP_DEV_DIR 優先指定隔離目錄", func(t *testing.T) {
		tmp := t.TempDir()
		execDir := filepath.Join(tmp, "portable")
		customDev := filepath.Join(tmp, "custom_dev")

		got := resolveRuntimeBaseDir(execDir, customDev)
		if got != customDev {
			t.Fatalf("預期回傳 %q，實際為 %q", customDev, got)
		}
		if info, err := os.Stat(customDev); err != nil || !info.IsDir() {
			t.Fatalf("預期自動建立隔離目錄 %q", customDev)
		}
	})

	t.Run("build/bin 搭配 wails.json (v2) 自動隔離至 build/dev", func(t *testing.T) {
		root := t.TempDir()
		execDir := filepath.Join(root, "build", "bin")
		if err := os.MkdirAll(execDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "wails.json"), []byte("{}"), 0644); err != nil {
			t.Fatal(err)
		}

		want := filepath.Join(root, "build", "dev")
		if got := resolveRuntimeBaseDir(execDir, ""); got != want {
			t.Fatalf("預期回傳 %q，實際為 %q", want, got)
		}
	})

	t.Run("build/bin 搭配 build/config.yml (v3) 自動隔離至 build/dev", func(t *testing.T) {
		root := t.TempDir()
		execDir := filepath.Join(root, "build", "bin")
		if err := os.MkdirAll(execDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "build", "config.yml"), []byte("name: WinCMP\n"), 0644); err != nil {
			t.Fatal(err)
		}

		want := filepath.Join(root, "build", "dev")
		if got := resolveRuntimeBaseDir(execDir, ""); got != want {
			t.Fatalf("預期回傳 %q，實際為 %q", want, got)
		}
	})

	t.Run("build/bin 搭配 go.mod 自動隔離至 build/dev", func(t *testing.T) {
		root := t.TempDir()
		execDir := filepath.Join(root, "build", "bin")
		if err := os.MkdirAll(execDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module wincmp\n"), 0644); err != nil {
			t.Fatal(err)
		}

		want := filepath.Join(root, "build", "dev")
		if got := resolveRuntimeBaseDir(execDir, ""); got != want {
			t.Fatalf("預期回傳 %q，實際為 %q", want, got)
		}
	})

	t.Run("一般使用者目錄即使命名為 build/bin 但無專案標記時不誤判", func(t *testing.T) {
		root := t.TempDir()
		execDir := filepath.Join(root, "build", "bin")
		if err := os.MkdirAll(execDir, 0755); err != nil {
			t.Fatal(err)
		}

		if got := resolveRuntimeBaseDir(execDir, ""); got != execDir {
			t.Fatalf("預期維持 %q，實際為 %q", execDir, got)
		}
	})
}
