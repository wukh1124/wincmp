package process

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	net "github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
	"wincmp/internal/config"
	"wincmp/internal/i18n"
	portutil "wincmp/internal/port"
	"wincmp/internal/preset"
)

// shellMetaChars 命令注入中繼字元（雙引號另以成對規則處理）
// 注意：反斜線 (\) 不在禁止清單中，因為 Windows 路徑必須使用反斜線（如 C:\Users\...）
const shellMetaChars = "&|;<>$`!(){}[]"

var (
	cmdStartDetachPattern = regexp.MustCompile(`(^|[\s;&|])cmd(\.exe)?\s+(/[ck]\s+)+"?start(\s|"|$)`)
	psStartProcessPattern = regexp.MustCompile(`(powershell(\.exe)?|pwsh(\.exe)?)\b[\s\S]*\bstart-process\b`)
	nulRedirectPattern    = regexp.MustCompile(`(?i)>nul\b`)
)

// firstCommandToken 取得指令第一個 token，支援成對雙引號路徑（含空白）
func firstCommandToken(cmd string) string {
	trimmed := strings.TrimSpace(cmd)
	if strings.HasPrefix(trimmed, `"`) {
		if end := strings.Index(trimmed[1:], `"`); end >= 0 {
			return trimmed[1 : 1+end]
		}
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// validateRuntimeCommandChars 檢查中繼字元與雙引號是否成對
// 允許成對雙引號包住含空白的 Windows 路徑；引號內外皆禁止 shell 中繼字元
func validateRuntimeCommandChars(cmd string) error {
	inQuote := false
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if c == '"' {
			inQuote = !inQuote
			continue
		}
		if strings.IndexByte(shellMetaChars, c) >= 0 {
			return fmt.Errorf("unsafe metachar: %c", c)
		}
	}
	if inQuote {
		return fmt.Errorf("unbalanced double quotes")
	}
	return nil
}

// sanitizeRuntimeCommand 清理 Runtime 啟動指令中的危險中繼字元
// 允許的: 一般路徑、參數路徑、成對雙引號路徑、冒號、空格、斜線、反斜線、點、等號、百分比（佔位符）、減號、底線、>nul
// 禁止的: start 前綴、cmd start / PowerShell Start-Process 脫鉤、& | ; < > $ ` ! ( ) { } [ ]、不成對引號
func sanitizeRuntimeCommand(cmd string) (string, error) {
	trimmed := strings.TrimSpace(cmd)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "start ") || lower == "start" {
		return "", fmt.Errorf("%s", i18n.T("啟動指令不應包含 start 前綴（如 'start npm run dev'）。WinCMP 已具備全自動進程生命週期與背景日誌管理，請直接輸入原生指令。"))
	}
	if cmdStartDetachPattern.MatchString(lower) {
		return "", fmt.Errorf("%s", i18n.T("啟動指令不應透過 cmd start 脫鉤執行。WinCMP 已具備全自動進程生命週期與背景日誌管理，請直接輸入原生指令。"))
	}
	if psStartProcessPattern.MatchString(lower) {
		return "", fmt.Errorf("%s", i18n.T("啟動指令不應透過 PowerShell Start-Process 脫鉤執行。WinCMP 已具備全自動進程生命週期與背景日誌管理，請直接輸入原生指令。"))
	}

	// 允許 Windows 靜默重導 >nul；其餘中繼字元仍禁止
	temp := nulRedirectPattern.ReplaceAllString(cmd, "___REDIRECT_NUL___")
	if err := validateRuntimeCommandChars(temp); err != nil {
		return "", fmt.Errorf("%s", i18n.Tfmt("啟動指令含不安全的字元，已拒絕執行: %s", cmd))
	}
	return cmd, nil
}

// validateDomainName 驗證域名只包含合法字元
func validateDomainName(domain string) bool {
	if domain == "" {
		return false
	}
	validDomain := regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9\-]*[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9\-]*[a-zA-Z0-9])?)*$`)
	return validDomain.MatchString(domain)
}

// RuntimeServiceKey 取得 Runtime 服務的唯一鍵
func RuntimeServiceKey(projectID string) string {
	return "runtime_" + projectID
}

// CheckRuntimeEnv 檢查外部 Runtime 是否可用，回傳版本號和錯誤
func CheckRuntimeEnv(runtime string) (string, error) {
	switch runtime {
	case "python":
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "python", "-V")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%s", i18n.Tfmt("Python 未安裝或未加入 PATH: %v", err))
		}
		return strings.TrimSpace(string(out)), nil
	case "go", "go_air", "go_run":
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "version")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%s", i18n.Tfmt("Go 未安裝或未加入 PATH: %v", err))
		}
		return strings.TrimSpace(string(out)), nil
	case "php":
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "php", "-v")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%s", i18n.Tfmt("PHP 未安裝或未加入 PATH: %v", err))
		}
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		return strings.TrimSpace(lines[0]), nil
	default:
		return "", nil
	}
}

// IsRuntimeTypeNeedEnvCheck 判斷是否需要檢查外部環境變數
func IsRuntimeTypeNeedEnvCheck(runtimeType string) bool {
	switch runtimeType {
	case "python", "go_air", "go_run", "go", "php":
		return true
	default:
		return false
	}
}

// CheckSystemRuntimeAvailable 檢查系統 PATH 中是否有可用的 Node.js 或 Bun
// 回傳執行檔路徑和是否找到的布林值
func CheckSystemRuntimeAvailable(runtimeType string) (string, bool) {
	var target string
	switch runtimeType {
	case "node":
		target = "npm"
	case "bun":
		target = "bun"
	default:
		return "", false
	}

	// 1. 優先使用 Go 標準庫 exec.LookPath 尋找系統 PATH
	if path, err := exec.LookPath(target); err == nil && path != "" {
		return path, true
	}

	// 2. 備用方案: 透過 cmd.exe 執行 where 指令
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "where", target)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err == nil && len(out) > 0 {
		// 取第一個路徑（where 會回傳所有匹配項，每行一個）
		paths := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(paths) > 0 {
			path := strings.TrimSpace(paths[0])
			path = strings.TrimRight(path, "\r") // 移除可能殘留的 \r
			if path != "" {
				return path, true
			}
		}
	}
	return "", false
}

// buildRuntimeCommand 根據 Preset 與 Runtime 類型建構執行指令
func buildRuntimeCommand(project config.ProjectConfig, exePath string) string {
	port := project.RuntimePort
	p := preset.GetPreset(project.Type)
	if port == 0 {
		port = p.DefaultPort
		if port == 0 {
			port = 3000
		}
	}
	host := "0.0.0.0"

	// 如果有自定義指令且非空，優先使用（Custom 類型、Custom 執行器或使用者手動覆寫）
	if project.Command != "" && (project.Type == "custom" || project.RuntimeType == "custom" || project.CommandDirty) {
		return replacePlaceholders(project.Command, port, host, project.RootPath, filepath.Dir(exePath))
	}

	// 根據專案類型與 Runtime 類型產生命令
	resolvedRuntime := project.RuntimeType
	if resolvedRuntime == "auto" {
		// auto resolve: 優先 bun，否則 node
		if strings.Contains(strings.ToLower(exePath), "bun") {
			resolvedRuntime = "bun"
		} else {
			resolvedRuntime = "node"
		}
	}

	switch project.Type {
	case "python", "python_django", "python_fastapi", "python_flask":
		return preset.BuildStartCommand(project.Type, resolvedRuntime, port, project.Command)

	case "go_api":
		if resolvedRuntime == "go_run" {
			return fmt.Sprintf("go run main.go")
		}
		return "air"

	case "pocketbase":
		return fmt.Sprintf("go run main.go serve --http=%s:%d", host, port)

	case preset.TypeLaravelWebSocket:
		return preset.BuildStartCommand(project.Type, resolvedRuntime, port, project.Command)

	case "next", "nuxt", "astro", "vite", preset.TypeLaravelVite:
		tmpl, ok := p.CommandTemplates[resolvedRuntime]
		if !ok {
			tmpl, ok = p.CommandTemplates["node"]
		}
		if !ok {
			tmpl, ok = p.CommandTemplates["bun"]
		}
		if ok && exePath != "" {
			cmd := replacePlaceholders(tmpl, port, host, project.RootPath, filepath.Dir(exePath))
			// 依據 exePath 判斷是否為 npm 或 bun
			isNPM := strings.Contains(strings.ToLower(exePath), "npm")
			if isNPM {
				// 保留 " run dev -- " 及之後的參數部分
				idx := strings.Index(cmd, " run ")
				if idx >= 0 {
					cmd = exePath + cmd[idx:]
				} else {
					cmd = exePath + " run dev"
				}
			} else {
				// bun: 保留 " run dev" 及之後的參數部分
				idx := strings.Index(cmd, " run ")
				if idx >= 0 {
					cmd = exePath + cmd[idx:]
				} else {
					cmd = exePath + " run dev"
				}
			}
			return cmd
		}

	default:
		// Custom 或未識別類型：如果有 Command 就用，否則嘗試以 exePath 啟動
		if project.Command != "" {
			return replacePlaceholders(project.Command, port, host, project.RootPath, filepath.Dir(exePath))
		}
		// Fallback: 使用舊邏輯
		return exePath + " run dev -- -p " + strconv.Itoa(port)
	}

	return ""
}

// replacePlaceholders 替換 WinCMP 佔位符
func replacePlaceholders(cmd string, port int, host, projectDir, binDir string) string {
	cmd = strings.ReplaceAll(cmd, "%PORT%", strconv.Itoa(port))
	cmd = strings.ReplaceAll(cmd, "%HOST%", host)
	cmd = strings.ReplaceAll(cmd, "%PROJECT_DIR%", projectDir)
	cmd = strings.ReplaceAll(cmd, "%BIN_DIR%", binDir)
	return cmd
}

// StartRuntime 啟動 Runtime 服務 (Node.js / Bun / Python / Go / Custom)
func (m *Manager) StartRuntime(project config.ProjectConfig, mode string, exePath string) error {
	serviceKey := RuntimeServiceKey(project.Name)

	if m.IsRunning(serviceKey) {
		m.log("runtime", "%s", i18n.Tfmt("⚠️ [%s] Runtime 進程已經在執行中", project.Name))
		return fmt.Errorf("%s", i18n.T("進程已在執行中"))
	}

	rootPath := project.RootPath
	if rootPath == "" {
		m.errorLog("runtime", i18n.Tfmt("[%s] 專案根目錄未設定", project.Name), nil)
		return fmt.Errorf("%s", i18n.T("專案根目錄未設定"))
	}

	// 檢查外部 Runtime 是否可用（使用 WinCMP 內建 PHP 時不檢查系統 PATH）
	if IsRuntimeTypeNeedEnvCheck(project.RuntimeType) && !(project.RuntimeType == "php" && project.UseWinCMPBin) {
		version, err := CheckRuntimeEnv(project.RuntimeType)
		if err != nil {
			m.errorLog("runtime", fmt.Sprintf("[%s] %v", project.Name, err), nil)
			return fmt.Errorf("%v", err)
		}
		if version != "" {
			m.log("runtime", "%s", i18n.Tfmt("ℹ️ [%s] 偵測到 %s", project.Name, version))
		}
	}

	// 檢查執行端口是否已被佔用
	port := project.RuntimePort
	if port == 0 {
		preset_ := preset.GetPreset(project.Type)
		port = preset_.DefaultPort
		if port == 0 {
			port = 3000
		}
	}
	if portutil.IsPortInUse(port) {
		m.errorLog("runtime", i18n.Tfmt("[%s] 端口 %d 目前已被其他進程佔用", project.Name, port), nil)
		return fmt.Errorf("%s: %d", i18n.T("指定的執行端口目前已被佔用"), port)
	}

	// 建構執行指令
	runtimeCmd := buildRuntimeCommand(project, exePath)
	if runtimeCmd == "" {
		m.errorLog("runtime", i18n.Tfmt("[%s] 無法建構啟動指令 (Runtime: %s, Type: %s)", project.Name, project.RuntimeType, project.Type), nil)
		return fmt.Errorf("%s", i18n.T("無法建構啟動指令"))
	}

	// 自訂啟動指令安全性驗證 (只允許執行專案根目錄內的腳本或執行檔)
	if targetExec := firstCommandToken(runtimeCmd); targetExec != "" {
		targetExec = strings.Trim(targetExec, `'`)
		isPath := strings.Contains(targetExec, "/") || strings.Contains(targetExec, "\\")
		isScriptSuffix := strings.HasSuffix(strings.ToLower(targetExec), ".bat") ||
			strings.HasSuffix(strings.ToLower(targetExec), ".exe") ||
			strings.HasSuffix(strings.ToLower(targetExec), ".cmd")

		localCheckPath := filepath.Join(rootPath, targetExec)
		_, localExistErr := os.Stat(localCheckPath)
		isLocalFile := localExistErr == nil

		if isPath || isScriptSuffix || isLocalFile {
			var targetAbs string
			var absErr error
			if filepath.IsAbs(targetExec) {
				targetAbs, absErr = filepath.Abs(targetExec)
			} else {
				targetAbs, absErr = filepath.Abs(localCheckPath)
			}
			if absErr != nil {
				m.errorLog("runtime", i18n.Tfmt("[%s] 啟動路徑解析失敗", project.Name), absErr)
				return fmt.Errorf("%s: %v", i18n.T("啟動路徑解析失敗"), absErr)
			}

			cleanRoot := filepath.Clean(rootPath)
			cleanTarget := filepath.Clean(targetAbs)

			if !strings.HasPrefix(strings.ToLower(cleanTarget), strings.ToLower(cleanRoot)) {
				errMsg := i18n.Tfmt("⚠️ 自訂指令只能執行專案目錄下的腳本或執行檔：%s (專案根目錄：%s)", targetExec, rootPath)
				m.errorLog("runtime", errMsg, nil)
				return fmt.Errorf("%s", errMsg)
			}
		}
	}

	// 建立專案 Runtime 專屬的 Job Object
	var job windows.Handle
	var jobErr error
	job, jobErr = windows.CreateJobObject(nil, nil)
	if jobErr == nil {
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
			BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
				LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
			},
		}
		_, _ = windows.SetInformationJobObject(
			job,
			windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)),
			uint32(unsafe.Sizeof(info)),
		)
	}

	// 清理啟動指令中的危險中繼字元，防止命令注入
	var err error
	runtimeCmd, err = sanitizeRuntimeCommand(runtimeCmd)
	if err != nil {
		m.errorLog("runtime", i18n.Tfmt("[%s] 啟動指令安全性驗證失敗", project.Name), err)
		return fmt.Errorf("%v", err)
	}

	// 記錄日誌訊息方便偵錯
	binMode := i18n.T("系統 PATH")
	if project.UseWinCMPBin {
		binMode = i18n.T("WinCMP 內建路徑")
	}
	m.log("runtime", "%s", i18n.Tfmt("🚀 [%s] 準備啟動。模式: %s", project.Name, binMode))
	m.log("runtime", "%s", i18n.Tfmt("💻 [%s] 啟動指令: %s", project.Name, runtimeCmd))

	// 環境變數處理
	env := os.Environ()

	// UseWinCMPBin: 將 bin/ 內的對應執行檔路徑加到 PATH 前面
	bundledRuntimeTypes := map[string]bool{
		"php": true, "node": true, "bun": true, "auto": true, "custom": true,
	}
	if project.UseWinCMPBin && bundledRuntimeTypes[project.RuntimeType] {
		if exePath != "" {
			binDir := filepath.Dir(exePath)
			if binDir != "." && binDir != "" {
				for i, e := range env {
					if strings.HasPrefix(strings.ToUpper(e), "PATH=") {
						env[i] = "PATH=" + binDir + ";" + e[5:]
						break
					}
				}
			}
			// 若執行內建 PHP CLI，必須注入 PHPRC 以載入 WinCMP 的 php.ini 與擴充模組（如 curl/openssl）
			if project.RuntimeType == "php" || strings.EqualFold(filepath.Base(exePath), "php.exe") {
				if phprcDir := config.PreparePHPCLIRuntimeDir(m.baseDir, binDir); phprcDir != "" {
					filtered := make([]string, 0, len(env)+1)
					for _, e := range env {
						if !strings.HasPrefix(strings.ToUpper(e), "PHPRC=") {
							filtered = append(filtered, e)
						}
					}
					env = append(filtered, "PHPRC="+phprcDir)
				}
			}
		}
	}


	// Python 在 Windows pipe 模式下預設使用系統語系編碼（如 CP950），不受 chcp 65001 影響；
	// 強制注入 UTF-8 環境變數以確保日誌與系統錯誤訊息不出現亂碼
	if isPythonRuntime(project, runtimeCmd) {
		env = applyPythonUTF8Env(env)
	}

	// 根據 Runtime 類型建構實際執行指令
	var startCmd *exec.Cmd
	switch project.RuntimeType {
	case "node", "bun", "auto":
		// Node.js / Bun 統一透過 cmd.exe 執行
		if mode == "Terminal" {
			innerCmd := "chcp 65001 >nul && " + runtimeCmd
			startCmd = exec.Command("cmd.exe", "/c", "start", "WinCMP Runtime: "+project.Name, "cmd.exe", "/k", innerCmd)
			startCmd.Dir = rootPath
			startCmd.Env = env
			startCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		} else {
			startCmd = exec.Command("cmd.exe", "/c", "chcp 65001 >nul && "+runtimeCmd)
			startCmd.Dir = rootPath
			startCmd.Env = env
			startCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		}
	case "python", "go_air", "go_run", "php", "custom":
		// Python / Go / Custom 直接透過 cmd.exe 執行
		if mode == "Terminal" {
			innerCmd := "chcp 65001 >nul && " + runtimeCmd
			startCmd = exec.Command("cmd.exe", "/c", "start", "WinCMP Runtime: "+project.Name, "cmd.exe", "/k", innerCmd)
			startCmd.Dir = rootPath
			startCmd.Env = env
			startCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		} else {
			startCmd = exec.Command("cmd.exe", "/c", "chcp 65001 >nul && "+runtimeCmd)
			startCmd.Dir = rootPath
			startCmd.Env = env
			startCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		}
	default:
		// 預設行為
		if mode == "Terminal" {
			innerCmd := "chcp 65001 >nul && " + runtimeCmd
			startCmd = exec.Command("cmd.exe", "/c", "start", "WinCMP Runtime: "+project.Name, "cmd.exe", "/k", innerCmd)
			startCmd.Dir = rootPath
			startCmd.Env = env
			startCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		} else {
			startCmd = exec.Command("cmd.exe", "/c", "chcp 65001 >nul && "+runtimeCmd)
			startCmd.Dir = rootPath
			startCmd.Env = env
			startCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		}
	}

	runtimeLabel := project.RuntimeType
	if runtimeLabel == "" || runtimeLabel == "auto" {
		if strings.Contains(strings.ToLower(exePath), "bun") {
			runtimeLabel = "bun"
		} else {
			runtimeLabel = "node"
		}
	}

	if mode == "Terminal" {
		m.log("runtime", "%s", i18n.Tfmt("▶️ [%s] 正在以 Terminal 模式啟動 %s", project.Name, runtimeLabel))

		if err := startCmd.Start(); err != nil {
			m.errorLog("runtime", i18n.Tfmt("[%s] 啟動失敗", project.Name), err)
			if job != 0 {
				windows.CloseHandle(job)
			}
			return err
		}

		if job != 0 {
			if hProcess, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(startCmd.Process.Pid)); err == nil {
				_ = windows.AssignProcessToJobObject(job, hProcess)
				_ = windows.CloseHandle(hProcess)
			}
		}

		go startCmd.Wait()

		// Terminal 模式用 Port 偵測管理生命週期
		m.registerRuntimeTerminal(serviceKey, project.Name, exePath, port, job)

		m.log("runtime", "%s", i18n.Tfmt("✅ [%s] Terminal 模式已啟動 (Port: %d)", project.Name, port))
		return nil
	}

	// ─── Background 模式 ───
	m.log("runtime", "%s", i18n.Tfmt("▶️ [%s] 正在以 Background 模式啟動 %s", project.Name, runtimeLabel))

	m.pipeRuntimeOutput(startCmd, "runtime", runtimeLabel+" ("+project.Name+")")

	if err := startCmd.Start(); err != nil {
		m.errorLog("runtime", i18n.Tfmt("[%s] 啟動失敗", project.Name), err)
		if job != 0 {
			windows.CloseHandle(job)
		}
		return err
	}

	if job != 0 {
		if hProcess, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(startCmd.Process.Pid)); err == nil {
			_ = windows.AssignProcessToJobObject(job, hProcess)
			_ = windows.CloseHandle(hProcess)
		}
	}

	state := m.registerWithJob(serviceKey, runtimeLabel+" ("+project.Name+")", exePath, []*exec.Cmd{startCmd}, job)

	// 背景監聽退出事件
	go func() {
		err := startCmd.Wait()
		if m.isExpectedRunning(serviceKey, state) {
			if err != nil {
				m.errorLog("runtime", i18n.Tfmt("[%s] 異常退出", project.Name), err)
			} else {
				m.log("runtime", "%s", i18n.Tfmt("ℹ️ [%s] Runtime 進程已結束", project.Name))
			}
			m.unregister(serviceKey)
		}
	}()

	// 背景 PID 動態更新
	go m.trackRuntimePIDs(serviceKey, project.Name, port, false)

	m.log("runtime", "%s", i18n.Tfmt("✅ [%s] Background 模式已啟動 (PID: %d)", project.Name, startCmd.Process.Pid))
	return nil
}

// trackRuntimePIDs 定期透過 Port 偵測進程，並抓取整個進程樹的 PID
func (m *Manager) trackRuntimePIDs(serviceKey, projectName string, port int, isTerminal bool) {
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()

	time.Sleep(5 * time.Second)

	ctx := m.GetContext(serviceKey)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pid := FindPIDByPort(port)
			if pid > 0 {
				pids := []int{pid}
				pids = append(pids, m.getChildPIDs(pid)...)
				m.UpdatePIDs(serviceKey, pids)
			} else if isTerminal {
				if m.isExpectedRunning(serviceKey, nil) {
					m.log("runtime", "%s", i18n.Tfmt("ℹ️ [%s] Terminal 模式 Runtime 已停止 (Port %d 已釋放)", projectName, port))
					m.unregister(serviceKey)
				}
				return
			}
		}
	}
}

// registerRuntimeTerminal 為 Terminal 模式註冊服務狀態
func (m *Manager) registerRuntimeTerminal(serviceKey, projectName, exePath string, port int, job windows.Handle) {
	ctx, cancel := context.WithCancel(context.Background())

	runtimeLabel := "Runtime"
	m.mu.Lock()
	m.services[serviceKey] = &ServiceState{
		Name:      runtimeLabel + " (" + projectName + ")",
		Running:   true,
		ExePath:   exePath,
		Commands:  nil,
		PIDs:      nil,
		StartTime: time.Now(),
		Ctx:       ctx,
		Cancel:    cancel,
		JobHandle: job,
	}
	m.mu.Unlock()

	go m.trackRuntimePIDs(serviceKey, projectName, port, true)
}

// StopRuntime 停止 Runtime 服務
func (m *Manager) StopRuntime(project config.ProjectConfig) error {
	serviceKey := RuntimeServiceKey(project.Name)

	m.mu.Lock()
	state, exists := m.services[serviceKey]
	if !exists || !state.Running {
		m.mu.Unlock()
		return fmt.Errorf("%s", i18n.Tfmt("服務 %s 未在運行", project.Name))
	}
	state.Stopping = true
	pids := state.PIDs
	cmds := state.Commands
	job := state.JobHandle
	m.mu.Unlock()

	// 如果有 Job Object，直接終止 Job，這會強制結束該 Job 內所有的子進程
	if job != 0 {
		_ = windows.TerminateJobObject(job, 0)
		_ = windows.CloseHandle(job)
		m.mu.Lock()
		if s, ok := m.services[serviceKey]; ok {
			s.JobHandle = 0
		}
		m.mu.Unlock()
		m.log("runtime", "%s", i18n.Tfmt("⏹️ [%s] 已透過 Job Object 強制結束所有 Runtime 子進程", project.Name))
	}

	runtimeLabel := project.RuntimeType
	if runtimeLabel == "" {
		runtimeLabel = "node"
	}

	// 1. 先終止最外層的啟動 Cmd 進程 (如 cmd.exe)
	for _, cmd := range cmds {
		if cmd != nil && cmd.Process != nil {
			if err := cmd.Process.Kill(); err != nil {
				if !isProcessFinished(err) {
					m.log("runtime", "%s", i18n.Tfmt("⚠️ [%s] 無法終止主程序 PID %d: %v", project.Name, cmd.Process.Pid, err))
				}
			} else {
				m.log("runtime", "%s", i18n.Tfmt("⏹️ [%s] 已終止主程序進程 (PID: %d)", project.Name, cmd.Process.Pid))
			}
		}
	}

	// 2. 策略 1: 用已知 PID 殺進程樹 (Background 模式)
	for _, pid := range pids {
		if pid <= 0 {
			continue
		}
		// 優先使用 Go 底層 TerminateProcess，這通常不會因為 PATH 等問題而失敗
		proc, err := os.FindProcess(pid)
		if err == nil {
			if killErr := proc.Kill(); killErr == nil {
				m.log("runtime", "%s", i18n.Tfmt("⏹️ [%s] 已透過 Go TerminateProcess 停止進程 (PID: %d)", project.Name, pid))
				continue
			} else if isProcessFinished(killErr) {
				// 程序本就已退出（如已被 Job Object 終止），無需再呼叫 taskkill
				continue
			}
		}

		// 備用方案: taskkill
		killCmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
		killCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		if out, err := killCmd.CombinedOutput(); err != nil {
			// Windows taskkill exit code 128 (ERROR_PROC_NOT_FOUND) 表示程序已不存在，視為已成功清理
			if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 128 {
				continue
			}
			m.log("runtime", "%s", i18n.Tfmt("⚠️ [%s] taskkill PID %d 失敗: %v (輸出: %s)", project.Name, pid, err, strings.TrimSpace(string(out))))
		} else {
			m.log("runtime", "%s", i18n.Tfmt("⏹️ [%s] 已透過 taskkill 停止 Runtime 進程樹 (PID: %d)", project.Name, pid))
		}
	}

	// 3. 策略 2: 透過 Port 反查 PID 殺除 (Terminal 模式保底)
	port := project.RuntimePort
	if port > 0 {
		time.Sleep(500 * time.Millisecond)
		residualPID := FindPIDByPort(port)
		if residualPID > 0 {
			proc, err := os.FindProcess(residualPID)
			if err == nil {
				if killErr := proc.Kill(); killErr == nil {
					m.log("runtime", "%s", i18n.Tfmt("⏹️ [%s] 已透過 Go TerminateProcess 停止殘留進程 (PID: %d)", project.Name, residualPID))
					m.unregister(serviceKey)
					m.log("runtime", "%s", i18n.Tfmt("⏹️ [%s] %s 已停止", project.Name, runtimeLabel))
					return nil
				}
			}

			killCmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(residualPID))
			killCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
			if out, err := killCmd.CombinedOutput(); err != nil {
				m.log("runtime", "%s", i18n.Tfmt("⚠️ [%s] 備用 taskkill PID %d 失敗: %v (輸出: %s)", project.Name, residualPID, err, strings.TrimSpace(string(out))))
			} else {
				m.log("runtime", "%s", i18n.Tfmt("⏹️ [%s] 已透過 Port %d 停止殘留進程 (PID: %d)", project.Name, port, residualPID))
			}
		}
	}

	m.unregister(serviceKey)
	m.log("runtime", "%s", i18n.Tfmt("⏹️ [%s] %s 已停止", project.Name, runtimeLabel))
	return nil
}

// pipeRuntimeOutput 將子程序的 stdout/stderr 透過管線傳送到 Terminal Logs
func (m *Manager) pipeRuntimeOutput(cmd *exec.Cmd, category string, serviceName string) {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.errorLog(category, i18n.Tfmt("%s: 建立 stdout pipe 失敗", serviceName), err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.errorLog(category, i18n.Tfmt("%s: 建立 stderr pipe 失敗", serviceName), err)
	}

	go func() {
		if stdout == nil {
			return
		}
		buf := make([]byte, 4096)
		for {
			n, err := stdout.Read(buf)
			if n > 0 {
				text := stripAnsi(string(buf[:n]))
				lines := strings.Split(text, "\n")
				for _, line := range lines {
					line = strings.TrimRight(line, "\r")
					if line != "" {
						m.log(category, "[%s] %s", serviceName, line)
					}
				}
			}
			if err != nil {
				return
			}
		}
	}()

	go func() {
		if stderr == nil {
			return
		}
		buf := make([]byte, 4096)
		for {
			n, err := stderr.Read(buf)
			if n > 0 {
				text := stripAnsi(string(buf[:n]))
				lines := strings.Split(text, "\n")
				for _, line := range lines {
					line = strings.TrimRight(line, "\r")
					if line != "" {
						m.log(category, "[%s:err] %s", serviceName, line)
					}
				}
			}
			if err != nil {
				return
			}
		}
	}()
}

// FindPIDByPort 透過 gopsutil 找到佔用某 Port 的 PID（取代 netstat shell 命令）
func FindPIDByPort(port int) int {
	if port <= 0 {
		return 0
	}

	conns, err := net.Connections("tcp")
	if err != nil || len(conns) == 0 {
		return findPIDByPortFallback(port)
	}

	for _, conn := range conns {
		if conn.Status == "LISTEN" && int(conn.Laddr.Port) == port {
			return int(conn.Pid)
		}
	}
	return 0
}

// findPIDByPortFallback 降級回 netstat 方式查詢 PID（gopsutil 失敗時使用）
func findPIDByPortFallback(port int) int {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "cmd", "/c", fmt.Sprintf("netstat -ano | findstr :%d", port))
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	out, err := cmd.CombinedOutput()
	if err != nil || len(out) == 0 {
		return 0
	}

	portSuffix := fmt.Sprintf(":%d", port)
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "LISTENING") {
			parts := strings.Fields(line)
			if len(parts) >= 5 {
				addr := parts[1]
				if strings.HasSuffix(addr, portSuffix) {
					pidStr := parts[len(parts)-1]
					pid, err := strconv.Atoi(pidStr)
					if err == nil && pid > 0 {
						return pid
					}
				}
			}
		}
	}
	return 0
}

// CheckRuntimeRunning 以 LISTEN PID 偵測 Runtime 是否仍在監聽該 Port（生命週期追蹤用）
func CheckRuntimeRunning(port int) bool {
	return FindPIDByPort(port) > 0
}

// IsPortAvailable 檢查指定端口是否可用（以 bind 測試為準，與 StartRuntime / KillProcessByPort 一致）
func IsPortAvailable(port int) bool {
	return !portutil.IsPortInUse(port)
}

// OccupiedProcessInfo 記錄佔用端口的進程資訊
type OccupiedProcessInfo struct {
	Name string `json:"name"`
	PID  int    `json:"pid"`
}

// GetPortOccupiedProcess 獲取佔用指定端口的進程資訊
func GetPortOccupiedProcess(port int) (*OccupiedProcessInfo, error) {
	// 出於 Windows 系統安全防護，禁止操作系統保留端口 (<= 1024) 與特定關鍵端口 (如 3389)
	if port <= 1024 || port == 3389 {
		return nil, fmt.Errorf("%s", i18n.T("系統安全保護：此端口為系統核心保留端口，不允許進行操作"))
	}

	pid := FindPIDByPort(port)
	if pid <= 0 {
		return nil, nil
	}

	p, err := process.NewProcess(int32(pid))
	if err != nil {
		return &OccupiedProcessInfo{Name: "", PID: pid}, nil
	}

	name, err := p.Name()
	if err != nil {
		return &OccupiedProcessInfo{Name: "", PID: pid}, nil
	}

	return &OccupiedProcessInfo{Name: name, PID: pid}, nil
}

// KillProcessByPort 強制結束佔用指定端口的進程
func KillProcessByPort(port int) error {
	// 出於 Windows 系統安全防護，禁止強制結束系統保留端口 (<= 1024) 與特定關鍵端口 (如 3389) 的進程
	if port <= 1024 || port == 3389 {
		return fmt.Errorf("%s", i18n.T("系統安全保護：此端口為系統核心保留端口，不允許強制結束進程"))
	}

	pid := FindPIDByPort(port)
	if pid > 0 {
		killCmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
		killCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // 隱藏 CMD 視窗
		if err := killCmd.Run(); err != nil {
			return fmt.Errorf("%s (PID: %d): %w", i18n.T("無法強制結束進程"), pid, err)
		}
	}

	// 端口已空閒則直接成功，避免無謂等待
	if !portutil.IsPortInUse(port) {
		return nil
	}

	// 輪詢等待 TCP 端口完全釋放 (最多等待 3 秒，每 150ms 檢查一次)
	for i := 0; i < 20; i++ {
		time.Sleep(150 * time.Millisecond)
		if !portutil.IsPortInUse(port) {
			return nil
		}
	}

	if portutil.IsPortInUse(port) {
		return fmt.Errorf("%s (Port: %d)", i18n.T("進程已送出終止信號，但端口尚未完全釋放，請稍候重試"), port)
	}

	return nil
}

// isPythonRuntime 判斷此次啟動是否為 Python 環境或指令（含 custom 模式呼叫 python/py）
func isPythonRuntime(project config.ProjectConfig, runtimeCmd string) bool {
	if project.RuntimeType == preset.RuntimePython {
		return true
	}
	switch project.Type {
	case preset.TypePython, preset.TypePythonDjango, preset.TypePythonFastAPI, preset.TypePythonFlask:
		return true
	}
	token := strings.Trim(firstCommandToken(runtimeCmd), "'")
	switch strings.ToLower(filepath.Base(token)) {
	case "python", "python.exe", "python3", "python3.exe", "py", "py.exe":
		return true
	}
	return false
}

// applyPythonUTF8Env 強制 Python 子行程使用 UTF-8 輸出，避免 Windows 非 UTF-8 系統編碼造成日誌亂碼
func applyPythonUTF8Env(env []string) []string {
	filtered := make([]string, 0, len(env)+2)
	for _, e := range env {
		upper := strings.ToUpper(e)
		if strings.HasPrefix(upper, "PYTHONUTF8=") || strings.HasPrefix(upper, "PYTHONIOENCODING=") {
			continue
		}
		filtered = append(filtered, e)
	}
	return append(filtered, "PYTHONUTF8=1", "PYTHONIOENCODING=utf-8")
}

// getChildPIDs 遞迴取得所有子進程 PID
func (m *Manager) getChildPIDs(parentPID int) []int {
	var pids []int
	if p, err := process.NewProcess(int32(parentPID)); err == nil {
		if children, err := p.Children(); err == nil {
			for _, c := range children {
				pids = append(pids, int(c.Pid))
				pids = append(pids, m.getChildPIDs(int(c.Pid))...)
			}
		}
	}
	return pids
}

// stripAnsi 移除 ANSI escape sequences
func stripAnsi(s string) string {
	var result strings.Builder
	i := 0
	for i < len(s) {
		if s[i] == '\x1b' {
			i++
			if i < len(s) && s[i] == '[' {
				i++
				for i < len(s) && !(s[i] >= '@' && s[i] <= '~') {
					i++
				}
				if i < len(s) {
					i++
				}
			}
		} else {
			result.WriteByte(s[i])
			i++
		}
	}
	return result.String()
}

// ===== 向後相容: 舊版 API 別名 =====

// NodeServiceKey 向後相容，內部呼叫 RuntimeServiceKey
func NodeServiceKey(projectID string) string {
	return RuntimeServiceKey(projectID)
}

// StartNode 向後相容，內部呼叫 StartRuntime
func (m *Manager) StartNode(project config.ProjectConfig, mode string, exePath string) error {
	return m.StartRuntime(project, mode, exePath)
}

// StopNode 向後相容，內部呼叫 StopRuntime
func (m *Manager) StopNode(project config.ProjectConfig) error {
	return m.StopRuntime(project)
}

// CheckNodeRunning 向後相容，內部呼叫 CheckRuntimeRunning
func CheckNodeRunning(port int) bool {
	return CheckRuntimeRunning(port)
}
