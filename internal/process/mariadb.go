package process

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"wincmp/internal/i18n"
)

const MariaDBExternalServiceKey = "mariadb-external"

// safeCleanDataDir 安全清除 data 目錄中的已知暫存檔
// 只刪除 mariadb 初始化已知的暫存檔，避免 RemoveAll 清空整個目錄
func safeCleanDataDir(dataDir string) error {
	// MariaDB 初始化已知的子目錄和暫存檔
	knownEntries := []string{
		"mysql",
		"performance_schema",
		"test",
		"ibdata1",
		"ib_logfile0",
		"ib_logfile1",
		"ib_buffer_pool",
		"auto.cnf",
		"multi-master.info",
		"aria_log_control",
		"aria_log.%",
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		for _, known := range knownEntries {
			if entry.Name() == known || strings.HasPrefix(entry.Name(), strings.TrimSuffix(known, "%")) {
				path := filepath.Join(dataDir, entry.Name())
				os.RemoveAll(path)
				break
			}
		}
	}
	return nil
}

func MariaDBServiceKey(version string) string {
	return "mariadb-" + version
}

func (m *Manager) getDBExecutableName(dbType string) string {
	if strings.EqualFold(dbType, "mysql") {
		return "mysqld.exe"
	}
	return "mariadbd.exe"
}

func (m *Manager) getAdminExecutableName(dbType string) string {
	if strings.EqualFold(dbType, "mysql") {
		return "mysqladmin.exe"
	}
	return "mariadb-admin.exe"
}

func (m *Manager) StartMariaDBAsync(
	version string,
	external bool,
	externalBasedir, externalDatadir, externalType string,
	port int,
) (done chan struct{}, errCh chan error) {
	done = make(chan struct{})
	errCh = make(chan error, 1)

	go func() {
		defer close(done)

		serviceKey := MariaDBExternalServiceKey
		displayName := i18n.T("外部 ") + externalType
		if !external {
			serviceKey = MariaDBServiceKey(version)
			displayName = "MariaDB " + version
		}

		if m.IsRunning(serviceKey) {
			errCh <- fmt.Errorf("%s", i18n.Tfmt("%s 已經在運行中", displayName))
			return
		}

		// 內建模式啟動前自癒：若偵測到其他版本或殘留 mariadbd.exe 仍在背景運行，先優雅關閉並等待釋放檔案鎖
		if !external {
			effectivePort := port
			if effectivePort <= 0 {
				effectivePort = 3306
			}
			m.ensureNoOtherMariaDBRunning(version, effectivePort)
		}

		var exePath, dataDir, myIniPath string
		var dbExeName string

		if external {
			dbExeName = m.getDBExecutableName(externalType)
			exePath = filepath.Join(externalBasedir, "bin", dbExeName)
			dataDir = externalDatadir

			if _, err := os.Stat(exePath); os.IsNotExist(err) {
				errCh <- fmt.Errorf("%s", i18n.Tfmt("執行檔不存在: %s，請確認 Basedir 路徑正確", exePath))
				return
			}
			if _, err := os.Stat(dataDir); os.IsNotExist(err) {
				errCh <- fmt.Errorf("%s", i18n.Tfmt("資料目錄不存在: %s，請先初始化資料庫", dataDir))
				return
			}
		} else {
			dbExeName = m.getDBExecutableName("mariadb")
			myIniPath = filepath.Join(m.baseDir, "conf", "my.ini")
			exePath = filepath.Join(m.baseDir, "bin", "mariadb", "mariadb-"+version, "bin", dbExeName)
			dataDir = filepath.Join(m.baseDir, "data", "mariadb")
			mysqlDBPath := filepath.Join(dataDir, "mysql")

			if _, err := os.Stat(mysqlDBPath); os.IsNotExist(err) {
				m.log("mariadb", "%s", i18n.Tfmt("目錄 %s 不存在，正在初始化 MariaDB 資料庫...", mysqlDBPath))

				// 安全清除：只刪除已知暫存檔，避免 RemoveAll 清空整個目錄
				if err := safeCleanDataDir(dataDir); err != nil {
					m.errorLog("mariadb", i18n.T("清除資料目錄暫存檔失敗"), err)
				}
				if err := os.MkdirAll(dataDir, 0700); err != nil {
					errCh <- fmt.Errorf("%s: %w", i18n.T("建立資料目錄失敗"), err)
					return
				}

				installDbExe := filepath.Join(m.baseDir, "bin", "mariadb", "mariadb-"+version, "bin", "mariadb-install-db.exe")
				initCmd := m.createCommand(installDbExe, "--datadir="+dataDir)
				m.pipeOutput(initCmd, "mariadb-init", "MariaDB-Init")

				if err := initCmd.Run(); err != nil {
					m.errorLog("mariadb", i18n.T("MariaDB 資料庫初始化失敗"), err)
					errCh <- fmt.Errorf("%s: %w", i18n.T("MariaDB 初始化失敗"), err)
					return
				}
				m.log("mariadb", "%s", i18n.T("✅ MariaDB 資料庫初始化完成"))
			}
		}

		var cmd *exec.Cmd
		var portLabel string
		if port > 0 {
			portLabel = fmt.Sprintf("%d", port)
		} else {
			portLabel = i18n.T("3306 (預設)")
		}

		if external {
			args := []string{"--basedir=" + externalBasedir, "--datadir=" + dataDir}
			if port > 0 {
				args = append(args, "--port="+fmt.Sprintf("%d", port))
			}
			args = append(args, "--console")
			cmd = m.createCommand(exePath, args...)
		} else {
			args := []string{"--defaults-file=" + myIniPath}
			if port > 0 {
				args = append(args, "--port="+fmt.Sprintf("%d", port))
			}
			args = append(args, "--console")
			cmd = m.createCommand(exePath, args...)
		}
		m.pipeOutput(cmd, "mariadb", "MariaDB")

		m.log("mariadb", "%s", i18n.Tfmt("🚀 啟動 %s...", displayName))
		m.log("mariadb", "%s", i18n.Tfmt("  執行檔: %s", exePath))
		m.log("mariadb", "%s", i18n.Tfmt("  Port: %s", portLabel))
		if external {
			m.log("mariadb", "%s", i18n.Tfmt("  Basedir: %s", externalBasedir))
			m.log("mariadb", "%s", i18n.Tfmt("  Datadir: %s", dataDir))
		} else {
			m.log("mariadb", "%s", i18n.Tfmt("  設定檔: %s", myIniPath))
		}

		if err := cmd.Start(); err != nil {
			m.errorLog("mariadb", i18n.Tfmt("%s 啟動失敗", displayName), err)
			errCh <- fmt.Errorf("%s: %w", i18n.Tfmt("%s 啟動失敗", displayName), err)
			return
		}

		state := m.register(serviceKey, displayName, exePath, []*exec.Cmd{cmd})
		m.log("mariadb", "%s", i18n.Tfmt("✅ %s 已啟動 (PID: %d)", displayName, cmd.Process.Pid))

		go m.waitForExit(cmd, serviceKey, state, "mariadb", displayName)
		errCh <- nil
	}()

	return done, errCh
}

func (m *Manager) StopMariaDB(
	version string,
	external bool,
	externalBasedir, externalType string,
	port int,
) error {
	serviceKey := MariaDBExternalServiceKey
	displayName := "外部 " + externalType
	if !external {
		serviceKey = MariaDBServiceKey(version)
		displayName = "MariaDB " + version
	}

	if !m.IsRunning(serviceKey) {
		return fmt.Errorf("%s", i18n.Tfmt("%s 未在運行", displayName))
	}

	m.log("mariadb", "%s", i18n.Tfmt("🛑 停止 %s...", displayName))

	var adminExe, waitDir, dbExeName string
	if external {
		dbExeName = m.getDBExecutableName(externalType)
		adminExe = filepath.Join(externalBasedir, "bin", m.getAdminExecutableName(externalType))
		waitDir = externalBasedir
	} else {
		dbExeName = m.getDBExecutableName("mariadb")
		waitDir = filepath.Join(m.baseDir, "bin", "mariadb", "mariadb-"+version)
		adminExe = filepath.Join(waitDir, "bin", m.getAdminExecutableName("mariadb"))
	}

	effectivePort := port
	if effectivePort <= 0 {
		effectivePort = 3306
	}

	m.markStopping(serviceKey)
	shutdownCmd := m.createCommand(adminExe, "-u", "root", "-P", fmt.Sprintf("%d", effectivePort), "shutdown")
	if err := shutdownCmd.Run(); err != nil {
		m.errorLog("mariadb", i18n.T("admin shutdown 失敗，改用強制終止"), err)
		if err := m.stopService(serviceKey); err != nil {
			m.errorLog("mariadb", i18n.Tfmt("%s 停止失敗", displayName), err)
			return err
		}
		WaitForProcessesInDirExit(waitDir, 5*time.Second, dbExeName)
	} else {
		// mariadb-admin shutdown 返回 0 僅代表送達指令，須等待 mariadbd 完成 InnoDB flush 並真正退出釋放檔案鎖
		WaitForProcessesInDirExit(waitDir, 10*time.Second, dbExeName)
		if procs, findErr := FindProcessesInDir(waitDir, dbExeName); findErr == nil && len(procs) > 0 {
			m.log("mariadb", "%s", i18n.T("等待 MariaDB 優雅關閉逾時，改用強制終止"))
			if err := m.stopService(serviceKey); err != nil {
				m.errorLog("mariadb", i18n.Tfmt("%s 停止失敗", displayName), err)
				return err
			}
			WaitForProcessesInDirExit(waitDir, 3*time.Second, dbExeName)
		} else {
			m.unregister(serviceKey)
		}
	}

	m.log("mariadb", "%s", i18n.Tfmt("✅ %s 已停止", displayName))
	return nil
}

// StopAllBundledMariaDB 停止所有運行中的內建 MariaDB 版本及 bin/mariadb 下的殘留行程。
// 回傳停止前是否曾有內建 MariaDB 運行（供依賴更新流程決定安裝後是否自動重啟）。
func (m *Manager) StopAllBundledMariaDB(port int) bool {
	effectivePort := port
	if effectivePort <= 0 {
		effectivePort = 3306
	}

	wasRunning := false
	for _, key := range m.GetRunningKeysByPrefix("mariadb-") {
		if key == MariaDBExternalServiceKey {
			continue
		}
		wasRunning = true
		ver := strings.TrimPrefix(key, "mariadb-")
		if err := m.StopMariaDB(ver, false, "", "", effectivePort); err != nil {
			m.errorLog("mariadb", i18n.Tfmt("停止舊版 MariaDB %s 失敗", ver), err)
		}
	}

	mariadbBaseDir := filepath.Join(m.baseDir, "bin", "mariadb")
	if procs, err := FindProcessesInDir(mariadbBaseDir, "mariadbd.exe"); err == nil && len(procs) > 0 {
		wasRunning = true
		m.gracefulStopOrphanMariaDB(mariadbBaseDir, procs, effectivePort)
	}

	return wasRunning
}

// ensureNoOtherMariaDBRunning 啟動指定內建 MariaDB 版本前，確認無其他版本或殘留 mariadbd.exe 佔用資料目錄與 Port。
func (m *Manager) ensureNoOtherMariaDBRunning(targetVersion string, port int) {
	targetKey := MariaDBServiceKey(targetVersion)

	for _, key := range m.GetRunningKeysByPrefix("mariadb-") {
		if key == targetKey || key == MariaDBExternalServiceKey {
			continue
		}
		otherVer := strings.TrimPrefix(key, "mariadb-")
		m.log("mariadb", "%s", i18n.Tfmt("偵測到舊版 MariaDB %s 仍在背景運行，正在自動優雅關閉...", otherVer))
		if err := m.StopMariaDB(otherVer, false, "", "", port); err != nil {
			m.errorLog("mariadb", i18n.Tfmt("自動關閉舊版 MariaDB %s 失敗", otherVer), err)
		}
	}

	mariadbBaseDir := filepath.Join(m.baseDir, "bin", "mariadb")
	if procs, err := FindProcessesInDir(mariadbBaseDir, "mariadbd.exe"); err == nil && len(procs) > 0 {
		m.log("mariadb", "%s", i18n.Tfmt("偵測到 %d 個未受控的殘留 MariaDB 行程，正在嘗試優雅關閉...", len(procs)))
		m.gracefulStopOrphanMariaDB(mariadbBaseDir, procs, port)
	}
}

// gracefulStopOrphanMariaDB 嘗試以同目錄的 mariadb-admin.exe 優雅關閉殘留行程，超時或失敗才強制終止。
func (m *Manager) gracefulStopOrphanMariaDB(mariadbBaseDir string, procs []ProcessInfo, port int) {
	if len(procs) > 0 {
		adminExe := filepath.Join(filepath.Dir(procs[0].ImagePath), "mariadb-admin.exe")
		if _, err := os.Stat(adminExe); err == nil {
			shutdownCmd := m.createCommand(adminExe, "-u", "root", "-P", fmt.Sprintf("%d", port), "shutdown")
			if err := shutdownCmd.Run(); err == nil {
				WaitForProcessesInDirExit(mariadbBaseDir, 8*time.Second, "mariadbd.exe")
			}
		}
	}

	if remaining, err := FindProcessesInDir(mariadbBaseDir, "mariadbd.exe"); err == nil && len(remaining) > 0 {
		pids, termErr := TerminateProcessesInDir(mariadbBaseDir, 3*time.Second, "mariadbd.exe")
		if termErr != nil {
			m.errorLog("mariadb", i18n.T("終止殘留 MariaDB 行程失敗"), termErr)
		} else if len(pids) > 0 {
			m.log("mariadb", "%s", i18n.Tfmt("已強制終止 %d 個殘留 MariaDB 行程: %v", len(pids), pids))
		}
	}
}
