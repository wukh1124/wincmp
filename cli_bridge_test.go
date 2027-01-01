package main

import (
	"os"
	"path/filepath"
	"testing"

	"wincmp/internal/cli"
	"wincmp/internal/config"
)

func TestCLIAutoSyncFingerprintAndWatcherSync(t *testing.T) {
	baseDir := t.TempDir()
	php82Dir := filepath.Join(baseDir, "bin", "php", "php-8.2.37")
	php85Dir := filepath.Join(baseDir, "bin", "php", "php-8.5.14")
	confPhpDir := filepath.Join(baseDir, "conf", "php")

	for _, dir := range []string{php82Dir, confPhpDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(confPhpDir, "php.ini"), []byte("[PHP]\nmemory_limit = 256M\n"), 0644); err != nil {
		t.Fatalf("write php.ini: %v", err)
	}
	for _, f := range []string{"php.exe", "php-cgi.exe"} {
		if err := os.WriteFile(filepath.Join(php82Dir, f), []byte("stub"), 0644); err != nil {
			t.Fatalf("write %s: %v", f, err)
		}
	}

	cfg := &config.WincmpConfig{
		Global: config.GlobalConfig{
			CLI: config.DefaultCLISettings(),
		},
	}
	app := &App{
		baseDir: baseDir,
		appCfg:  cfg,
	}
	defer app.closeAllLogWriters()

	// 1. 首次巡檢應建立 Shim 並將預設 PHP 設為 8.2
	if synced := app.checkAndAutoSyncCLI(); !synced {
		t.Fatalf("首次 checkAndAutoSyncCLI 應回傳 true")
	}
	if got := app.appCfg.Global.CLI.DefaultPHP; got != "8.2" {
		t.Fatalf("預期首次預設 PHP 為 8.2，實際為 %q", got)
	}
	if _, err := os.Stat(filepath.Join(cli.ShimDir(baseDir), "php82.cmd")); err != nil {
		t.Fatalf("預期產生 php82.cmd，但 stat 失敗: %v", err)
	}

	// 2. 無變動時再次巡檢不應重複觸發
	if synced := app.checkAndAutoSyncCLI(); synced {
		t.Fatalf("環境無變動時 checkAndAutoSyncCLI 應回傳 false")
	}

	// 3. 模擬使用者手動解壓新版 PHP 8.5 至 bin/php/，巡檢應自動重掃並產出 php85.cmd
	if err := os.MkdirAll(php85Dir, 0755); err != nil {
		t.Fatalf("mkdir php85: %v", err)
	}
	for _, f := range []string{"php.exe", "php-cgi.exe"} {
		if err := os.WriteFile(filepath.Join(php85Dir, f), []byte("stub"), 0644); err != nil {
			t.Fatalf("write php85 %s: %v", f, err)
		}
	}
	if synced := app.checkAndAutoSyncCLI(); !synced {
		t.Fatalf("新增 PHP 目錄後 checkAndAutoSyncCLI 應自動觸發同步")
	}
	if _, err := os.Stat(filepath.Join(cli.ShimDir(baseDir), "php85.cmd")); err != nil {
		t.Fatalf("預期自動產生 php85.cmd，但 stat 失敗: %v", err)
	}

	// 4. 模擬終端機執行 wincmp-php use 8.5 改寫 .active_php，巡檢應自動同步回設定檔
	if err := os.WriteFile(cli.ActivePHPFile(baseDir), []byte("8.5\n"), 0644); err != nil {
		t.Fatalf("write .active_php: %v", err)
	}
	if synced := app.checkAndAutoSyncCLI(); !synced {
		t.Fatalf("修改 .active_php 後 checkAndAutoSyncCLI 應自動同步")
	}
	if got := app.appCfg.Global.CLI.DefaultPHP; got != "8.5" {
		t.Fatalf("預期終端切換後設定同步為 8.5，實際為 %q", got)
	}

	// 5. 模擬誤刪 bin/cli/php.cmd，巡檢應自動自癒補回
	phpCmd := filepath.Join(cli.ShimDir(baseDir), "php.cmd")
	if err := os.Remove(phpCmd); err != nil {
		t.Fatalf("remove php.cmd: %v", err)
	}
	if synced := app.checkAndAutoSyncCLI(); !synced {
		t.Fatalf("移除 php.cmd 後 checkAndAutoSyncCLI 應自動自癒重建")
	}
	if _, err := os.Stat(phpCmd); err != nil {
		t.Fatalf("預期自癒補回 php.cmd，但 stat 失敗: %v", err)
	}

	// 6. 模擬手動修改 conf/php/php.ini（變更大小），巡檢應自動刷新 CLI runtime php.ini
	if err := os.WriteFile(filepath.Join(confPhpDir, "php.ini"), []byte("[PHP]\nmemory_limit = 512M\nmax_execution_time = 120\n"), 0644); err != nil {
		t.Fatalf("update php.ini: %v", err)
	}
	if synced := app.checkAndAutoSyncCLI(); !synced {
		t.Fatalf("修改 conf/php/php.ini 後 checkAndAutoSyncCLI 應自動同步")
	}

	// 7. 模擬使用者點擊「停止 CLI」（Enabled=false），應清理受管 Shim 檔且不再於背景重建
	disabledCfg := app.appCfg.Global.CLI.Clone()
	disabledCfg.Enabled = false
	if _, err := app.SaveCLISettings(disabledCfg); err != nil {
		t.Fatalf("停用 CLI 失敗: %v", err)
	}
	if _, err := os.Stat(phpCmd); !os.IsNotExist(err) {
		t.Fatalf("停用 CLI 後預期移除 php.cmd，但檔案仍存在")
	}
	if synced := app.checkAndAutoSyncCLI(); synced {
		t.Fatalf("停用狀態下巡檢不應自動重建 Shim")
	}
}
