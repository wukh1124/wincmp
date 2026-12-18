package scanner

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// TestScanBinDirPHPVersionOrdering 驗證同分支存在多個 patch 目錄時，保留數值上較新的版本。
// 回歸：舊實作以字串比較版本，會把 "8.4.9" 誤判為比 "8.4.10" 新。
func TestScanBinDirPHPVersionOrdering(t *testing.T) {
	base := t.TempDir()
	for _, v := range []string{"8.4.9", "8.4.10"} {
		dir := filepath.Join(base, "bin", "php", "php-"+v)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("建立 PHP 目錄失敗: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "php-cgi.exe"), []byte{}, 0644); err != nil {
			t.Fatalf("建立 php-cgi.exe 失敗: %v", err)
		}
	}

	// 走內部函式以繞過 5 分鐘掃描快取，確保測試互不污染
	res, err := scanBinDirInternal(base)
	if err != nil {
		t.Fatalf("掃描 bin 目錄失敗: %v", err)
	}
	if len(res.PHPList) != 1 {
		t.Fatalf("同分支應只保留一個版本，實際保留 %d 個", len(res.PHPList))
	}
	if got := res.PHPList[0].Version; got != "8.4.10" {
		t.Errorf("應保留較新的 8.4.10，實際保留 %s", got)
	}
	if len(res.SkippedPHP) != 1 || res.SkippedPHP[0] != "8.4.9" {
		t.Errorf("應記錄被略過的 8.4.9，實際為 %v", res.SkippedPHP)
	}
}

// TestCompareVersions 驗證版本比較為數值分段，而非字串比較
func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a    string
		b    string
		want int
	}{
		{"8.4.9", "8.4.10", -1},
		{"8.5.12", "8.4.27", 1},
		{"8.3.36", "8.3.36", 0},
		{"v8.5.12", "8.5.12", 0},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q, %q) = %d, 預期 %d", c.a, c.b, got, c.want)
		}
	}
}

// TestScanBinDirConcurrentAndInvalidate 驗證併發呼叫 ScanBinDir 安全且 InvalidateScanCache 可立即刷新結果
func TestScanBinDirConcurrentAndInvalidate(t *testing.T) {
	base := t.TempDir()
	caddyDir := filepath.Join(base, "bin", "caddy", "caddy-2.9.0")
	if err := os.MkdirAll(caddyDir, 0755); err != nil {
		t.Fatalf("建立 Caddy 目錄失敗: %v", err)
	}
	if err := os.WriteFile(filepath.Join(caddyDir, "caddy.exe"), []byte{}, 0644); err != nil {
		t.Fatalf("建立 caddy.exe 失敗: %v", err)
	}

	InvalidateScanCache()
	defer InvalidateScanCache()

	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	versions := make(chan string, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := ScanBinDir(base)
			if err != nil {
				errs <- err
				return
			}
			if len(res.CaddyList) != 1 {
				errs <- os.ErrNotExist
				return
			}
			versions <- res.CaddyList[0].Version
		}()
	}
	wg.Wait()
	close(errs)
	close(versions)

	for err := range errs {
		t.Fatalf("併發 ScanBinDir 失敗: %v", err)
	}
	for v := range versions {
		if v != "2.9.0" {
			t.Errorf("預期掃描到 2.9.0，實際為 %s", v)
		}
	}

	// 新增一個 PHP 版本並失效快取後，應立即掃描到新版本
	phpDir := filepath.Join(base, "bin", "php", "php-8.4.11")
	if err := os.MkdirAll(phpDir, 0755); err != nil {
		t.Fatalf("建立 PHP 目錄失敗: %v", err)
	}
	if err := os.WriteFile(filepath.Join(phpDir, "php-cgi.exe"), []byte{}, 0644); err != nil {
		t.Fatalf("建立 php-cgi.exe 失敗: %v", err)
	}

	InvalidateScanCache()
	res, err := ScanBinDir(base)
	if err != nil {
		t.Fatalf("失效快取後 ScanBinDir 失敗: %v", err)
	}
	if len(res.PHPList) != 1 || res.PHPList[0].Version != "8.4.11" {
		t.Errorf("預期失效快取後掃描到 PHP 8.4.11，實際為 %+v", res.PHPList)
	}
}

// TestScanBinDirComposerPharAndBat 驗證同時支援 composer.phar 與 composer.bat 的多版本掃描與降序排序
func TestScanBinDirComposerPharAndBat(t *testing.T) {
	base := t.TempDir()
	pharDir := filepath.Join(base, "bin", "composer", "composer-2.11.2")
	batDir := filepath.Join(base, "bin", "composer", "composer-2.2.25")
	if err := os.MkdirAll(pharDir, 0755); err != nil {
		t.Fatalf("建立 composer-2.11.2 目錄失敗: %v", err)
	}
	if err := os.MkdirAll(batDir, 0755); err != nil {
		t.Fatalf("建立 composer-2.2.25 目錄失敗: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pharDir, "composer.phar"), []byte{}, 0644); err != nil {
		t.Fatalf("建立 composer.phar 失敗: %v", err)
	}
	if err := os.WriteFile(filepath.Join(batDir, "composer.bat"), []byte{}, 0644); err != nil {
		t.Fatalf("建立 composer.bat 失敗: %v", err)
	}

	res, err := scanBinDirInternal(base)
	if err != nil {
		t.Fatalf("掃描 Composer 失敗: %v", err)
	}
	if len(res.ComposerList) != 2 {
		t.Fatalf("預期掃描到 2 個 Composer 版本，實際為 %d", len(res.ComposerList))
	}
	if res.ComposerList[0].Version != "2.11.2" || res.ComposerList[1].Version != "2.2.25" {
		t.Errorf("預期依版本由新到舊排序 [2.11.2, 2.2.25]，實際為 %+v", res.ComposerList)
	}
}

// TestScanBinDirSkippedVersions 驗證各依賴的舊版本分組規則：
// - PHP / MariaDB 依 Major.Minor 分組（保留不同 LTS / 分支，僅標記同分支舊 patch）
// - Composer / Caddy / Mailpit / HeidiSQL / Redis / Node 依 Major 分組（保留跨大版本共存，僅標記同 Major 舊版）
func TestScanBinDirSkippedVersions(t *testing.T) {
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

	// Composer: 1.10.27 (保留), 2.11.2 (應標記清理), 2.11.4 (保留)
	mustWrite("bin/composer/composer-1.10.27/composer.phar")
	mustWrite("bin/composer/composer-2.11.2/composer.phar")
	mustWrite("bin/composer/composer-2.11.4/composer.phar")

	// MariaDB: 10.11.9 (不同 Major.Minor 保留), 11.4.10 / 11.4.13 (應標記清理), 11.4.14 (保留)
	mustWrite("bin/mariadb/mariadb-10.11.9/bin/mariadbd.exe")
	mustWrite("bin/mariadb/mariadb-11.4.10/bin/mariadbd.exe")
	mustWrite("bin/mariadb/mariadb-11.4.13/bin/mariadbd.exe")
	mustWrite("bin/mariadb/mariadb-11.4.14/bin/mariadbd.exe")

	// HeidiSQL: 12.22 (應標記清理), 12.23 (保留)
	mustWrite("bin/heidisql/heidisql-12.22/heidisql.exe")
	mustWrite("bin/heidisql/heidisql-12.23/heidisql.exe")

	// Mailpit: 1.34.0 (應標記清理), 1.35.0 (保留)
	mustWrite("bin/mailpit/mailpit-1.34.0/mailpit.exe")
	mustWrite("bin/mailpit/mailpit-1.35.0/mailpit.exe")

	// Caddy: 2.10.2 (應標記清理), 2.11.9 (保留)
	mustWrite("bin/caddy/caddy-2.10.2/caddy.exe")
	mustWrite("bin/caddy/caddy-2.11.9/caddy.exe")

	// Node: 20.18.0 (不同 Major 保留), 24.23.0 (應標記清理), 24.24.0 (保留)
	mustWrite("bin/node/node-20.18.0/npm.cmd")
	mustWrite("bin/node/node-24.23.0/npm.cmd")
	mustWrite("bin/node/node-24.24.0/npm.cmd")

	// PHP: 8.3.38 (保留), 8.4.28 (應標記清理), 8.4.29 (保留)
	mustWrite("bin/php/php-8.3.38/php-cgi.exe")
	mustWrite("bin/php/php-8.4.28/php-cgi.exe")
	mustWrite("bin/php/php-8.4.29/php-cgi.exe")

	InvalidateScanCache()
	res, err := ScanBinDir(baseDir)
	if err != nil {
		t.Fatalf("ScanBinDir 失敗: %v", err)
	}

	assertSliceEq := func(name string, got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s: 預期 %v，實際 %v", name, want, got)
			return
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s[%d]: 預期 %s，實際 %s", name, i, want[i], got[i])
			}
		}
	}

	assertSliceEq("composer", res.SkippedVersions["composer"], []string{"2.11.2"})
	assertSliceEq("mariadb", res.SkippedVersions["mariadb"], []string{"11.4.13", "11.4.10"})
	assertSliceEq("heidisql", res.SkippedVersions["heidisql"], []string{"12.22"})
	assertSliceEq("mailpit", res.SkippedVersions["mailpit"], []string{"1.34.0"})
	assertSliceEq("caddy", res.SkippedVersions["caddy"], []string{"2.10.2"})
	assertSliceEq("node", res.SkippedVersions["node"], []string{"24.23.0"})
	assertSliceEq("php", res.SkippedVersions["php"], []string{"8.4.28"})
	assertSliceEq("SkippedPHP", res.SkippedPHP, []string{"8.4.28"})
}
