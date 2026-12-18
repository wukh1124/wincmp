package process

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"wincmp/internal/config"
	"wincmp/internal/i18n"
	"wincmp/internal/scanner"
)

// PHPServiceKey 產生 PHP-CGI 服務的唯一識別 key
func PHPServiceKey(version string) string {
	return "php-" + version
}

// StartPHPCGI 啟動指定版本的 PHP-CGI 行程（多 port 負載平衡）
// 對應 bat 指令:
//
//	start "" /b bin\php\php-8.2.30\php-cgi.exe -b 127.0.0.1:9821
//	start "" /b bin\php\php-8.2.30\php-cgi.exe -b 127.0.0.1:9822
//	start "" /b bin\php\php-8.2.30\php-cgi.exe -b 127.0.0.1:9823
func (m *Manager) StartPHPCGI(phpInfo scanner.PHPVersionInfo) error {
	serviceKey := PHPServiceKey(phpInfo.Version)

	if m.IsRunning(serviceKey) {
		return fmt.Errorf("%s", i18n.Tfmt("PHP-CGI %s 已經在運行中", phpInfo.Version))
	}

	// 啟動前自癒：若同 Major.Minor 分支仍有舊 patch 正在運行，先停止以釋放相同的 FastCGI Port 基數
	if phpInfo.MajorMin != "" {
		branchPrefix := "php-" + phpInfo.MajorMin + "."
		for _, runningKey := range m.GetRunningKeysByPrefix(branchPrefix) {
			if runningKey == serviceKey {
				continue
			}
			oldVer := strings.TrimPrefix(runningKey, "php-")
			m.log("php", "%s", i18n.Tfmt("偵測到同分支舊版 PHP-CGI %s 仍在運行，正在自動停止...", oldVer))
			if err := m.StopPHPCGI(oldVer); err != nil {
				m.errorLog("php", i18n.Tfmt("停止同分支舊版 PHP-CGI %s 失敗", oldVer), err)
			}
		}
		phpBaseDir := filepath.Join(m.baseDir, "bin", "php")
		if entries, err := os.ReadDir(phpBaseDir); err == nil {
			for _, entry := range entries {
				if !entry.IsDir() || !strings.HasPrefix(entry.Name(), branchPrefix) {
					continue
				}
				if entry.Name() == "php-"+phpInfo.Version {
					continue
				}
				oldDir := filepath.Join(phpBaseDir, entry.Name())
				if procs, findErr := FindProcessesInDir(oldDir, "php-cgi.exe"); findErr == nil && len(procs) > 0 {
					m.log("php", "%s", i18n.Tfmt("偵測到 %d 個殘留舊版 PHP-CGI (%s) 行程，正在自動清理...", len(procs), entry.Name()))
					_, _ = TerminateProcessesInDir(oldDir, 2*time.Second, "php-cgi.exe")
				}
			}
		}
	}

	ports := phpInfo.GetPHPPorts()
	m.log("php", "%s", i18n.Tfmt("🚀 啟動 PHP-CGI %s (%d 個行程)...", phpInfo.Version, len(ports)))
	m.log("php", "%s", i18n.Tfmt("  執行檔: %s", phpInfo.ExePath))

	// 為 PHP 動態注入 PATH 環境變數（確保 DLL 依賴正確載入）
	phpDir := filepath.Dir(phpInfo.ExePath)
	env := append(os.Environ(),
		fmt.Sprintf("PATH=%s;%s", phpDir, os.Getenv("PATH")),
		"PHP_FCGI_MAX_REQUESTS=10000",
	)

	// 確保 php.ini 已具備 OPcache 優化配置（相容舊版本升級與手動重啟場景）
	_ = config.EnsurePHPIniOptimizations(m.baseDir)

	// 使用通用的 conf/php/php.ini 作為來源，並依版本 ext/ 實際 DLL 狀況解析相容設定
	phpIniPath := config.ResolveEffectivePHPIni(m.baseDir, phpDir)
	extDir := filepath.Join(phpDir, "ext")

	// 檢查並自動下載／比對更新 cacert.pem
	cacertPath := m.ensureCacert()

	cmds := make([]*exec.Cmd, 0, len(ports))

	for _, port := range ports {
		bindAddr := fmt.Sprintf("127.0.0.1:%d", port)

		// 將 cacert.pem 的路徑轉換為正斜線，避免 Windows 路徑反斜線被 PHP 轉義或解析錯誤
		cacertSlashPath := filepath.ToSlash(cacertPath)
		cmd := exec.Command(phpInfo.ExePath,
			"-c", phpIniPath,
			"-d", "extension_dir="+extDir,
			"-d", "openssl.cafile="+cacertSlashPath,
			"-d", "curl.cainfo="+cacertSlashPath,
			"-b", bindAddr,
		)
		cmd.Dir = m.baseDir
		cmd.Env = env
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}

		// PHP-CGI 的輸出通常不多，但仍擷取 stderr
		m.pipeOutput(cmd, "php", fmt.Sprintf("PHP-%s", phpInfo.MajorMin))

		if err := cmd.Start(); err != nil {
			// 有一個啟動失敗，終止已啟動的
			m.errorLog("php", i18n.Tfmt("PHP-CGI %s 在 Port %d 啟動失敗", phpInfo.Version, port), err)
			for _, c := range cmds {
				if c.Process != nil {
					_ = c.Process.Kill()
				}
			}
			return fmt.Errorf("%s: %w", i18n.Tfmt("PHP-CGI %s 啟動失敗", phpInfo.Version), err)
		}

		m.log("php", "  ✓ PID %d → %s", cmd.Process.Pid, bindAddr)
		cmds = append(cmds, cmd)
	}

	state := m.register(serviceKey, "PHP-CGI "+phpInfo.Version, phpInfo.ExePath, cmds)
	m.log("php", "%s", i18n.Tfmt("✅ PHP-CGI %s 已啟動 (%s)", phpInfo.Version, phpInfo.GetPortRangeStr()))

	m.monitorPHPCGIProcesses(serviceKey, phpInfo.Version, state, cmds, ports)

	return nil
}

// monitorPHPCGIProcesses 監控每個 PHP-CGI 行程退出；單一程序退出更新 PID，全部退出時註銷服務
func (m *Manager) monitorPHPCGIProcesses(serviceKey, version string, state *ServiceState, cmds []*exec.Cmd, ports []int) {
	var exitedCount int32
	for i, cmd := range cmds {
		go func(c *exec.Cmd, port int) {
			err := c.Wait()
			remaining := atomic.AddInt32(&exitedCount, 1)
			total := int32(len(cmds))
			stillRunning := total - remaining
			// 主動停止或已切換至新啟動實例時，不誤報異常退出
			if !m.isExpectedRunning(serviceKey, state) {
				return
			}
			if stillRunning > 0 {
				// 還有程序在運行：從 PID 列表移除已退出的，但保持服務運行
				if c.Process != nil {
					m.RemovePID(serviceKey, c.Process.Pid)
				}
				if err != nil {
					m.errorLog("php", i18n.Tfmt("PHP-CGI %s (Port %d) 異常退出，剩餘 %d 個程序", version, port, stillRunning), err)
				} else {
					m.log("php", "%s", i18n.Tfmt("ℹ️ PHP-CGI %s (Port %d) 已退出，剩餘 %d 個程序", version, port, stillRunning))
				}
			} else {
				// 所有程序都已退出
				if err != nil {
					m.errorLog("php", i18n.Tfmt("PHP-CGI %s 最後一個程序 (Port %d) 異常退出", version, port), err)
				} else {
					m.log("php", "%s", i18n.Tfmt("ℹ️ PHP-CGI %s 所有程序已退出", version))
				}
				m.unregister(serviceKey)
			}
		}(cmd, ports[i])
	}
}

// StopPHPCGI 停止指定版本的所有 PHP-CGI 行程
func (m *Manager) StopPHPCGI(version string) error {
	serviceKey := PHPServiceKey(version)

	if !m.IsRunning(serviceKey) {
		return fmt.Errorf("%s", i18n.Tfmt("PHP-CGI %s 未在運行", version))
	}

	m.log("php", "%s", i18n.Tfmt("🛑 停止 PHP-CGI %s...", version))
	if err := m.stopService(serviceKey); err != nil {
		m.errorLog("php", i18n.Tfmt("PHP-CGI %s 停止失敗", version), err)
		return err
	}
	m.log("php", "%s", i18n.Tfmt("✅ PHP-CGI %s 已停止", version))
	return nil
}

// ensureCacert 確保 conf/ssl/cacert.pem 存在，並於 SHA-256 與依賴目錄不符時安全更新
func (m *Manager) ensureCacert() string {
	cacertPath := filepath.Join(m.baseDir, "conf", "ssl", "cacert.pem")
	depPath := filepath.Join(m.baseDir, "conf", "dependencies.json")
	depCfg, err := config.LoadDependencies(depPath)
	if err != nil {
		depCfg = config.DefaultDependencies
	}

	url := "https://curl.se/ca/cacert.pem"
	expectedSHA256 := ""
	if item, ok := depCfg["cacert"]; ok {
		if item.URL != "" {
			url = item.URL
		}
		expectedSHA256 = strings.TrimSpace(item.SHA256)
	}

	if _, statErr := os.Stat(cacertPath); os.IsNotExist(statErr) {
		m.log("php", "%s", i18n.T("ℹ️ 未檢測到 cacert.pem，準備自動從網際網路下載..."))
		m.log("php", "%s", i18n.Tfmt("🌐 正在從 %s 下載 cacert.pem...", url))
		if err := downloadCacert(url, cacertPath, expectedSHA256); err != nil {
			m.errorLog("php", i18n.T("❌ 下載 cacert.pem 失敗，可能會影響 PHP 的 SSL 連線功能"), err)
		} else {
			m.log("php", "%s", i18n.T("✅ cacert.pem 下載並設定成功！"))
		}
		return cacertPath
	}

	if expectedSHA256 != "" {
		actualSHA256, hashErr := fileSHA256(cacertPath)
		if hashErr != nil || !strings.EqualFold(actualSHA256, expectedSHA256) {
			m.log("php", "%s", i18n.T("發現新版 cacert.pem，正在更新 CA 憑證包..."))
			if err := downloadCacert(url, cacertPath, expectedSHA256); err != nil {
				// 離線或校驗失敗時保留現有憑證，避免影響 PHP-CGI 啟動
				m.errorLog("php", i18n.T("更新 cacert.pem 失敗，將繼續使用現有憑證包"), err)
			} else {
				m.log("php", "%s", i18n.T("cacert.pem 已更新至最新版本"))
			}
		}
	}

	return cacertPath
}

// fileSHA256 計算本地檔案的 SHA-256 十六進位字串
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// downloadCacert 從指定網址下載 cacert.pem 證書、校驗 SHA-256 並原子替換到本地
func downloadCacert(url, dest, expectedSHA256 string) error {
	// 確保目錄存在
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return fmt.Errorf("無法建立目錄: %w", err)
	}

	// 建立臨時檔案，下載並校驗完成後再重命名，避免下載中斷或校驗失敗損壞原檔
	tmpDest := dest + ".tmp"
	out, err := os.Create(tmpDest)
	if err != nil {
		return fmt.Errorf("無法建立臨時檔案: %w", err)
	}
	defer func() {
		out.Close()
		_ = os.Remove(tmpDest) // 如果成功，Rename 後此處 Remove 會回傳錯誤（可忽略）
	}()

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("下載請求失敗: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("伺服器回應錯誤狀態碼: %d", resp.StatusCode)
	}

	h := sha256.New()
	if _, err = io.Copy(out, io.TeeReader(resp.Body, h)); err != nil {
		return fmt.Errorf("寫入檔案失敗: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("關閉臨時檔案失敗: %w", err)
	}

	if expectedSHA256 != "" {
		actual := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(actual, expectedSHA256) {
			return fmt.Errorf("SHA-256 校驗失敗 (預期 %s，實際 %s)", expectedSHA256, actual)
		}
	}

	if err := os.Rename(tmpDest, dest); err != nil {
		return fmt.Errorf("重新命名檔案失敗: %w", err)
	}

	return nil
}
