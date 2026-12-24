package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"wincmp/internal/crypto"
)

// WincmpConfig 是 conf/wincmp.json 的頂層結構
type WincmpConfig struct {
	Global   GlobalConfig    `json:"global"`
	Projects []ProjectConfig `json:"projects"`
}

// GlobalConfig 全域設定
type GlobalConfig struct {
	DefaultWWW string `json:"default_www"`
	DefaultSSL string `json:"default_ssl"`
	LogFile    string `json:"log_file"`

	DependencyURL string `json:"dependency_url"`

	// 系統設定
	RestoreLastState bool             `json:"restore_last_state"`
	MinimizeToTray   bool             `json:"minimize_to_tray"`
	RunOnBoot        bool             `json:"run_on_boot"`
	Theme            string           `json:"theme"`     // 主題設定: "light", "dark", "system" (預設)
	Language         string           `json:"language"`  // 語言設定: "zh-TW" (預設), "en-US"
	FontSize         string           `json:"font_size"` // 字型大小設定: "small" (預設), "medium", "large"
	LastServiceState LastServiceState `json:"last_service_state,omitempty"`

	// 日誌設定
	LogLevel        string `json:"log_level"`
	LogToConsole    bool   `json:"log_to_console"`
	MaxLogRetention int    `json:"max_log_retention"` // 天數
	MaxLogLines     int    `json:"max_log_lines"`     // UI 顯示行數限制

	AutoUpdateHosts      bool   `json:"auto_update_hosts"`       // 自動更新 Hosts
	TerminalShell        string `json:"terminal_shell"`          // 終端 Shell 設定: "powershell.exe", "cmd.exe" 等
	AutoCheckUpdate      bool   `json:"auto_check_update"`       // 背景定時檢查更新
	LastCheckUpdateTime  int64  `json:"last_check_update_time"`  // 上次背景自動檢查更新的時間戳記
	HasUpdateAvailable   bool   `json:"has_update_available"`    // 是否已偵測到尚未安裝的新版本
	LatestUpdateVersion  string `json:"latest_update_version"`   // 偵測到的新版本號
	AutoCheckUpdateHours int    `json:"auto_check_update_hours"` // 自動檢查間隔（小時），預設 6

	PHP PHPSettings `json:"php,omitempty"`
	CLI CLISettings `json:"cli,omitempty"`

	MariaDBExternal bool   `json:"mariadb_external"`
	MariaDBBasedir  string `json:"mariadb_basedir"`
	MariaDBDatadir  string `json:"mariadb_datadir"`
	MariaDBType     string `json:"mariadb_type"`
	MariaDBPort     int    `json:"mariadb_port"`
	MariaDBUser     string `json:"mariadb_user"`
	MariaDBPassword string `json:"mariadb_password"`

	MailpitSMTPPort int  `json:"mailpit_smtp_port,omitempty"` // SMTP 端口 (預設 1025)
	MailpitHTTPPort int  `json:"mailpit_http_port,omitempty"` // 網頁端口 (預設 8025)
	MailpitUseDB    bool `json:"mailpit_use_db,omitempty"`    // 是否使用 database 持久化存儲
	RedisPort       int  `json:"redis_port,omitempty"`        // Redis 端口 (預設 6379)

	// Onboarding 引導氣泡顯示狀態
	WincmpOnboardingShown    bool `json:"wincmp_onboarding_shown"`
	WincmpDepOnboardingShown bool `json:"wincmp_dep_onboarding_shown"`
	WincmpSidebarGuideShown  bool `json:"wincmp_sidebar_guide_shown"`
}

// LastServiceState 記錄各個服務上次關閉時的狀態
type LastServiceState struct {
	Caddy   bool            `json:"caddy"`
	MariaDB bool            `json:"mariadb"`
	Mailpit bool            `json:"mailpit"`
	Redis   bool            `json:"redis"`
	PHP     map[string]bool `json:"php"` // key 為 PHP 版本號 (例: "8.2.30"), value 為啟動狀態
}

// Clone 複製 LastServiceState，避免共享 PHP map 參考
func (s LastServiceState) Clone() LastServiceState {
	cloned := s
	if s.PHP != nil {
		cloned.PHP = make(map[string]bool, len(s.PHP))
		for k, v := range s.PHP {
			cloned.PHP[k] = v
		}
	}
	return cloned
}

// PHPSettings 控制 PHP 進程數量與基礎 Port
type PHPSettings struct {
	ProcessesPerVersion int            `json:"processes_per_version"` // 預設值 (例如 3)
	Processes           map[string]int `json:"processes"`             // 個別版本設定 (key 為 Minor Version, 如 "8.2")
}

// CLISettings 控制 WinCMP 本機 CLI Shim (bin/cli) 與外部終端／IDE 整合設定
// 結構預留未來擴充其他工具（如 Node.js）之欄位空間，第一版實作 PHP 與 Composer
type CLISettings struct {
	Enabled           bool              `json:"enabled"`                       // 是否啟用 bin/cli Shim 自動同步
	DefaultPHP        string            `json:"default_php,omitempty"`         // 預設 PHP 分支 (Major.Minor，如 "8.2")；空值時自動選取最新版
	IncludeComposer   bool              `json:"include_composer"`              // 是否同步提供 composer shim
	AutoBranchAlias   bool              `json:"auto_branch_alias"`             // 是否自動產生各分支別名 (php82, php85 等)
	CustomAliases     map[string]string `json:"custom_aliases,omitempty"`      // 使用者自訂 PHP 別名 -> Major.Minor (如 "php-legacy": "7.4")
	CustomIDESettings []string          `json:"custom_ide_settings,omitempty"` // 使用者手動新增的自訂 IDE settings.json 路徑清單
}

// DefaultCLISettings 回傳預設的 CLI 設定
func DefaultCLISettings() CLISettings {
	return CLISettings{
		Enabled:         true,
		IncludeComposer: true,
		AutoBranchAlias: true,
	}
}

// Clone 深度複製 CLISettings，避免共用 map/slice 參考
func (c CLISettings) Clone() CLISettings {
	cloned := c
	if c.CustomAliases != nil {
		cloned.CustomAliases = make(map[string]string, len(c.CustomAliases))
		for k, v := range c.CustomAliases {
			cloned.CustomAliases[k] = v
		}
	}
	if c.CustomIDESettings != nil {
		cloned.CustomIDESettings = make([]string, len(c.CustomIDESettings))
		copy(cloned.CustomIDESettings, c.CustomIDESettings)
	}
	return cloned
}

// ProjectConfig 單一專案設定
type ProjectConfig struct {
	ID             string   `json:"id,omitempty"`
	Name           string   `json:"name"`
	Domains        []string `json:"domains"`
	Type           string   `json:"type,omitempty"`         // 專案類型: "static", "laravel", "next", "nuxt", "astro", "vite", "python", "python_django", "python_fastapi", "python_flask", "go_api", "pocketbase", "custom"
	RuntimeType    string   `json:"runtime_type,omitempty"` // 執行器: "auto", "none", "node", "bun", "python", "go_air", "go_run", "custom"
	PHPVersion     string   `json:"php_version"`
	RootPath       string   `json:"root_path"`
	SSLCrt         string   `json:"ssl_crt"`
	SSLKey         string   `json:"ssl_key"`
	UseSSL         bool     `json:"use_ssl"`
	Enabled        bool     `json:"enabled"`
	RuntimePort    int      `json:"runtime_port,omitempty"`
	RuntimeMode    string   `json:"runtime_mode,omitempty"`    // "Background" 或 "Terminal"
	RuntimeVersion string   `json:"runtime_version,omitempty"` // "24.14.1" 等
	Command        string   `json:"command,omitempty"`         // 自定義啟動指令 (Custom 類型或手動覆寫)
	CustomCommand  string   `json:"custom_command,omitempty"`  // 使用者自訂並填寫過的啟動指令備份
	CommandDirty   bool     `json:"command_dirty,omitempty"`   // 使用者是否手動修改過 Command
	UseWinCMPBin   bool     `json:"use_wincmp_bin,omitempty"`  // 是否使用 WinCMP 內建執行檔 (bundled runtime)

	// ConfigExists 快取：Caddy 設定檔是否存在（避免每次渲染都 os.Stat）
	ConfigExists bool `json:"-"`

	// Deprecated: 向後相容
	UseEnvBin   bool   `json:"use_env_bin,omitempty"`
	NodePort    int    `json:"node_port,omitempty"`
	NodeMode    string `json:"node_mode,omitempty"`
	NodeVersion string `json:"node_version,omitempty"`
}

// migrateLegacyNodeFields 將舊版欄位遷移至新模型
func migrateLegacyNodeFields(cfg *WincmpConfig) {
	for i := range cfg.Projects {
		p := &cfg.Projects[i]
		// 1. 舊版 Port/Mode/Version 欄位遷移
		if p.RuntimePort == 0 && p.NodePort > 0 {
			p.RuntimePort = p.NodePort
		}
		if p.RuntimeMode == "" && p.NodeMode != "" {
			p.RuntimeMode = p.NodeMode
		}
		if p.RuntimeVersion == "" && p.NodeVersion != "" {
			p.RuntimeVersion = p.NodeVersion
		}
		if !p.UseWinCMPBin && p.UseEnvBin {
			p.UseWinCMPBin = p.UseEnvBin
		}

		// 2. 舊版 Type 語義遷移
		if p.RuntimeType == "" {
			switch p.Type {
			case "node", "bun":
				p.RuntimeType = p.Type
			case "python":
				p.RuntimeType = "python"
			case "go":
				p.RuntimeType = "go_air"
			case "custom":
				p.RuntimeType = "custom"
			case "laravel":
				p.RuntimeType = "none"
			}
		}

		// 3. 新版 Type 遷移 (舊版 "go" → "go_api")
		switch p.Type {
		case "go":
			p.Type = "go_api"
		case "node", "bun":
			// 舊版 node/bun 類型：如果有框架偵測結果會在 main.go 處理
			// 否則 fallback 為 vite
			if p.RuntimeType == p.Type {
				p.Type = "vite"
			}
		}

		// 4. 新版 RuntimeType 遷移
		switch p.RuntimeType {
		case "go":
			p.RuntimeType = "go_air"
		}

		// 5. 靜態類型 / Laravel / PHP 不需要 Runtime
		if p.Type == "" || p.Type == "static" || p.Type == "laravel" || p.Type == "php" {
			p.RuntimeType = "none"
			p.RuntimePort = 0
		}

		// 清理舊欄位
		p.NodePort = 0
		p.NodeMode = ""
		p.NodeVersion = ""
		p.UseEnvBin = false
	}
}

// DefaultDependencyURL 是預設從遠端取得建議依賴版本的 URL
const DefaultDependencyURL = "https://raw.githubusercontent.com/wukh1124/wincmp/main/conf/dependencies.json"

// Load 從指定路徑載入 wincmp.json 設定檔
func Load(path string) (*WincmpConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("無法讀取設定檔 %s: %w", path, err)
	}

	var cfg WincmpConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("無法解析設定檔 %s: %w", path, err)
	}

	// 向後相容：舊版 node_port/node_mode/node_version → 新版 runtime_*
	migrateLegacyNodeFields(&cfg)

	// 載入後解密 MariaDB 密碼（向後相容：明文密碼直接回傳）
	if crypto.IsEncrypted(cfg.Global.MariaDBPassword) {
		dec, err := crypto.Decrypt(cfg.Global.MariaDBPassword)
		if err != nil {
			// 解密失敗時保留原文，避免阻斷正常使用
			_ = err
		} else {
			cfg.Global.MariaDBPassword = dec
		}
	}

	// 補全可能缺失的預設依賴更新網址
	if cfg.Global.DependencyURL == "" {
		cfg.Global.DependencyURL = DefaultDependencyURL
	}

	// 檢查並進行設定修正，若有修改則主動寫回 wincmp.json 檔
	needsSave := false

	// 1. 語言設定合法性檢查 (僅支援 zh-TW 與 en-US)
	validLangs := map[string]bool{"zh-TW": true, "en-US": true}
	if cfg.Global.Language == "" || !validLangs[cfg.Global.Language] {
		cfg.Global.Language = GetSystemLanguage()
		needsSave = true
	}

	// 2. 主題設定合法性檢查 (支援 carbon, cream, sketch)
	validThemes := map[string]bool{"carbon": true, "cream": true, "sketch": true}
	if cfg.Global.Theme == "" || !validThemes[cfg.Global.Theme] {
		cfg.Global.Theme = "sketch"
		needsSave = true
	}

	// 3. 字型大小設定合法性檢查 (支援 small, medium, large)
	validFontSizes := map[string]bool{"small": true, "medium": true, "large": true}
	if cfg.Global.FontSize == "" || !validFontSizes[cfg.Global.FontSize] {
		cfg.Global.FontSize = "large"
		needsSave = true
	}

	// 4. 預設終端為 powershell.exe
	if cfg.Global.TerminalShell == "" {
		cfg.Global.TerminalShell = "powershell.exe"
		needsSave = true
	}

	// 如果有進行設定修正，在初次加載時立刻同步修正磁碟上的 json 檔案
	if needsSave {
		_ = cfg.Save(path)
	}

	// 向後相容：若舊版 wincmp.json 中不含 "auto_check_update" 欄位，預設為開啟
	if !strings.Contains(string(data), "auto_check_update") {
		cfg.Global.AutoCheckUpdate = true
	}

	// 向後相容：若舊版 wincmp.json 中不含 "cli" 欄位，套用預設啟用配置
	if !strings.Contains(string(data), `"cli"`) {
		cfg.Global.CLI = DefaultCLISettings()
	}

	return &cfg, nil
}

// Save 將設定寫回 JSON 檔案，並在寫入前建立備份
func (c *WincmpConfig) Save(path string) error {
	// 1. 如果舊檔案存在，建立備份到 data/backup
	if _, err := os.Stat(path); err == nil {
		// 推導 data/backup 路徑 (假設 path 是 .../conf/wincmp.json)
		base := filepath.Dir(filepath.Dir(path))
		backupDir := filepath.Join(base, "data", "backup")
		os.MkdirAll(backupDir, 0700)

		bakPath := filepath.Join(backupDir, filepath.Base(path)+".bak")
		content, readErr := os.ReadFile(path)
		if readErr == nil {
			os.WriteFile(bakPath, content, 0600)
		}
	}

	// 2. 序列化新設定 (清理已遷移的舊欄位)
	for i := range c.Projects {
		c.Projects[i].NodePort = 0
		c.Projects[i].NodeMode = ""
		c.Projects[i].NodeVersion = ""
		c.Projects[i].UseEnvBin = false

		// 只有 laravel、laravel_websocket、laravel_vite 和 php 專案才可以有 php_version，其他清空
		if c.Projects[i].Type != "laravel" && c.Projects[i].Type != "laravel_websocket" && c.Projects[i].Type != "laravel_vite" && c.Projects[i].Type != "php" {
			c.Projects[i].PHPVersion = ""
		}
	}

	// 儲存前加密 MariaDB 密碼
	originalPassword := c.Global.MariaDBPassword
	if originalPassword != "" && !crypto.IsEncrypted(originalPassword) {
		enc, err := crypto.Encrypt(originalPassword)
		if err != nil {
			// 加密失敗時仍以明文儲存，記錄錯誤但不中斷
			_ = err
		} else {
			c.Global.MariaDBPassword = enc
		}
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("無法序列化設定: %w", err)
	}

	// 儲存後還原明文密碼（避免記憶體中的 cfg 被改為密文）
	c.Global.MariaDBPassword = originalPassword

	// 確保目錄存在並以暫存檔 + Rename 進行原子寫入，避免跨進程重啟交接時讀到半截 JSON
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("無法建立目錄 %s: %w", dir, err)
	}

	tmpFile, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("無法建立暫存設定檔 %s: %w", dir, err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("無法寫入暫存設定檔 %s: %w", tmpPath, err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("無法同步暫存設定檔 %s: %w", tmpPath, err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("無法關閉暫存設定檔 %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("無法寫入設定檔 %s: %w", path, err)
	}
	cleanupTmp = false

	return nil
}

// GetProjectRoot 取得專案的根目錄。若有自訂路徑則使用，否則使用預設 www 路徑。
func (c *WincmpConfig) GetProjectRoot(project ProjectConfig, baseDir string) string {
	root := project.RootPath
	if root == "" {
		wwwDir := c.Global.DefaultWWW
		if !filepath.IsAbs(wwwDir) {
			wwwDir = filepath.Join(baseDir, wwwDir)
		}
		root = filepath.Join(wwwDir, project.Name)
	}

	if project.Type == "laravel" || project.Type == "laravel_websocket" || project.Type == "laravel_vite" {
		cleanedBase := filepath.Base(filepath.Clean(root))
		if cleanedBase != "public" {
			root = filepath.Join(root, "public")
		}
	}
	return root
}

// GetProjectPhysicalRoot 取得專案的物理根目錄。若有自訂路徑則使用，否則使用預設 www 路徑，且不進行 Laravel 的 public 路徑轉換。
func (c *WincmpConfig) GetProjectPhysicalRoot(project ProjectConfig, baseDir string) string {
	root := project.RootPath
	if root == "" {
		wwwDir := c.Global.DefaultWWW
		if !filepath.IsAbs(wwwDir) {
			wwwDir = filepath.Join(baseDir, wwwDir)
		}
		root = filepath.Join(wwwDir, project.Name)
	}
	return root
}

// GetSSLCertPath 取得 SSL 憑證路徑
func (c *WincmpConfig) GetSSLCertPath(project ProjectConfig, baseDir string) string {
	if project.SSLCrt != "" {
		return project.SSLCrt
	}
	// 預設使用 domain 的第一個來推導
	if len(project.Domains) == 0 {
		return ""
	}
	sslDir := c.Global.DefaultSSL
	if !filepath.IsAbs(sslDir) {
		sslDir = filepath.Join(baseDir, sslDir)
	}
	return filepath.Join(sslDir, project.Domains[0]+".crt")
}

// GetSSLKeyPath 取得 SSL 金鑰路徑
func (c *WincmpConfig) GetSSLKeyPath(project ProjectConfig, baseDir string) string {
	if project.SSLKey != "" {
		return project.SSLKey
	}
	if len(project.Domains) == 0 {
		return ""
	}
	sslDir := c.Global.DefaultSSL
	if !filepath.IsAbs(sslDir) {
		sslDir = filepath.Join(baseDir, sslDir)
	}
	return filepath.Join(sslDir, project.Domains[0]+".key")
}

// RefreshConfigExists 預計算所有專案的 Caddy 設定檔是否存在
// 避免每次渲染 List 都重複 os.Stat()，提升 UI 效能
func (c *WincmpConfig) RefreshConfigExists(baseDir string) {
	sitesDir := filepath.Join(baseDir, "conf", "sites")
	for i := range c.Projects {
		caddyConfigPath := filepath.Join(sitesDir, c.Projects[i].Name+".caddy")
		if _, err := os.Stat(caddyConfigPath); err == nil {
			c.Projects[i].ConfigExists = true
		} else {
			c.Projects[i].ConfigExists = false
		}
	}
}

// SanitizeProjectName 清理專案名稱，移除 Windows 檔名禁用字元和 Shell 危險字元
// 將特殊字元替換為連字號，確保名稱可用於檔案路徑
func SanitizeProjectName(name string) string {
	if name == "" {
		return "project"
	}

	// Windows 檔名禁用字元: < > : " / \ | ? *
	// Shell 危險字元: & | ; < > $ " ! ( ) { } [ ] ' `
	// 額外清理: 空白字元
	specialChars := []string{
		"<", ">", ":", "\"", "/", "\\", "|", "?", "*",
		"&", "|", ";", "$", "!", "(", ")", "{", "}", "[", "]", "'", "`",
	}

	result := name
	for _, char := range specialChars {
		result = strings.ReplaceAll(result, char, "-")
	}

	// 空白字元也替換為連字號
	result = strings.ReplaceAll(result, " ", "-")
	result = strings.ReplaceAll(result, "\t", "-")

	// 連續連字號合併為單個
	for strings.Contains(result, "--") {
		result = strings.ReplaceAll(result, "--", "-")
	}

	// 去除首尾連字號
	result = strings.Trim(result, "-")

	// 如果清理後為空，回傳預設值
	if result == "" {
		return "project"
	}

	return result
}

// GetSystemLanguage 偵測 Windows 系統語言，預設回傳 "zh-TW" 或 "en-US"
func GetSystemLanguage() string {
	var buf [85]uint16 // LOCALE_NAME_MAX_LENGTH = 85
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	getUserDefaultLocaleName := kernel32.NewProc("GetUserDefaultLocaleName")
	r, _, _ := getUserDefaultLocaleName.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r > 0 {
		locale := syscall.UTF16ToString(buf[:])
		lower := strings.ToLower(locale)
		// 如果是中文語系 (zh-TW, zh-CN, zh-HK 等) 預設使用 zh-TW
		if strings.HasPrefix(lower, "zh") {
			return "zh-TW"
		}
	}
	// 否則預設為英文
	return "en-US"
}
