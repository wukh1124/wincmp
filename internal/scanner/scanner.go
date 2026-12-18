package scanner

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"wincmp/internal/config"
	"wincmp/internal/phpver"
)

// scanCache 快取掃描結果與 TTL
var (
	scanCacheMu   sync.RWMutex
	scanRunMu     sync.Mutex
	scanCache     *ScanResult
	scanCacheTime time.Time
	scanEpoch     uint64
	scanCacheTTL  = 2 * time.Second // 快取有效期限
)

// ServiceInfo 描述一個被掃描到的服務
type ServiceInfo struct {
	Name    string // 服務名稱 (caddy, mariadb, php)
	Version string // 版本號 (如 "8.4.3", "8.2.30")
	ExePath string // 完整執行檔路徑
}

// PHPVersionInfo 描述一個 PHP 版本及其 Port 配置
type PHPVersionInfo struct {
	Version         string   // 版本號 (如 "8.2.30")
	ExePath         string   // php-cgi.exe 路徑
	MajorMin        string   // 主版本.次版本 (如 "8.2")
	PortBase        int      // Port 基數 (如 38200)
	PortCount       int      // 行程數量 (預設 3)
	Extensions      []string // 已安裝的擴充模組檔案 (如 ["php_redis.dll"])
	HasRedisDLL     bool     // ext 目錄是否存在 php_redis.dll
	IniRedisEnabled bool     // conf/php/php.ini 是否已啟用 extension=redis
	RedisStatus     string   // "enabled" | "ini_disabled" | "missing_dll"
}

// ScanResult 掃描結果
type ScanResult struct {
	CaddyList    []ServiceInfo
	ComposerList []ServiceInfo
	HeidiSQLList []ServiceInfo
	MariaDBList  []ServiceInfo
	MailpitList  []ServiceInfo
	RedisList    []ServiceInfo
	NodeList        []ServiceInfo
	BunList         []ServiceInfo
	PHPList         []PHPVersionInfo
	SkippedPHP      []string            // 記錄被略過的舊 Patch 版本 (如 "8.2.28")，與 SkippedVersions["php"] 同步
	SkippedVersions map[string][]string // 各依賴同分支／同 Major 可安全清理的舊版本清單 (key: mariadb, caddy, mailpit, redis, composer, heidisql, node, php)
	// PHPLifecycle 為各 PHP 分支（含未安裝者）的官方支援狀態，供 UI 標示 EOL / 即將停止支援
	PHPLifecycle  []phpver.Branch
	HasGlobalNode bool `json:"has_global_node"`
	HasGlobalBun  bool `json:"has_global_bun"`
}

// ScanBinDir 掃描 bin/ 目錄，偵測已安裝的服務與版本
// 快取機制：2 秒內重複呼叫直接回傳快取結果；併發呼叫共用同一次掃描避免重複 I/O
func ScanBinDir(baseDir string) (*ScanResult, error) {
	scanCacheMu.RLock()
	if scanCache != nil && time.Since(scanCacheTime) < scanCacheTTL {
		result := *scanCache
		scanCacheMu.RUnlock()
		return &result, nil
	}
	scanCacheMu.RUnlock()

	scanRunMu.Lock()
	defer scanRunMu.Unlock()

	// 取得掃描執行鎖後再次檢查快取，避免啟動時多執行緒重複掃描磁碟
	scanCacheMu.RLock()
	if scanCache != nil && time.Since(scanCacheTime) < scanCacheTTL {
		result := *scanCache
		scanCacheMu.RUnlock()
		return &result, nil
	}
	epochBefore := scanEpoch
	scanCacheMu.RUnlock()

	result, err := scanBinDirInternal(baseDir)
	if err != nil {
		return nil, err
	}

	scanCacheMu.Lock()
	if scanEpoch == epochBefore {
		scanCache = result
		scanCacheTime = time.Now()
	}
	scanCacheMu.Unlock()

	resCopy := *result
	return &resCopy, nil
}

// InvalidateScanCache 主動清除掃描快取
func InvalidateScanCache() {
	scanCacheMu.Lock()
	scanCache = nil
	scanEpoch++
	scanCacheMu.Unlock()
}

// scanBinDirInternal 實際掃描邏輯
func scanBinDirInternal(baseDir string) (*ScanResult, error) {
	result := &ScanResult{
		SkippedVersions: make(map[string][]string),
	}

	// 檢測全域 Node 與 Bun 環境
	if _, err := exec.LookPath("node"); err == nil {
		result.HasGlobalNode = true
	}
	if _, err := exec.LookPath("bun"); err == nil {
		result.HasGlobalBun = true
	}

	binDir := filepath.Join(baseDir, "bin")

	// 1. 掃描 Caddy 版本
	caddyBaseDir := filepath.Join(binDir, "caddy")
	if entries, err := os.ReadDir(caddyBaseDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				// 檢查是否直接放 caddy.exe 在 bin/caddy/ (舊版相容)
				if entry.Name() == "caddy.exe" {
					caddyExe := filepath.Join(caddyBaseDir, "caddy.exe")
					result.CaddyList = append(result.CaddyList, ServiceInfo{
						Name:    "caddy",
						Version: "latest",
						ExePath: caddyExe,
					})
				}
				continue
			}

			// 檢查 caddy-x.y.z 格式的資料夾
			if strings.HasPrefix(entry.Name(), "caddy-") {
				caddyExe := filepath.Join(caddyBaseDir, entry.Name(), "caddy.exe")
				if _, err := os.Stat(caddyExe); err == nil {
					version := strings.TrimPrefix(entry.Name(), "caddy-")
					result.CaddyList = append(result.CaddyList, ServiceInfo{
						Name:    "caddy",
						Version: version,
						ExePath: caddyExe,
					})
				}
			}
		}
	}

	// 2. 掃描 MariaDB 版本
	mariadbDir := filepath.Join(binDir, "mariadb")
	if entries, err := os.ReadDir(mariadbDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "mariadb-") {
				continue
			}
			dirName := entry.Name()
			if strings.HasSuffix(dirName, "-winx64") {
				cleanName := strings.TrimSuffix(dirName, "-winx64")
				oldPath := filepath.Join(mariadbDir, dirName)
				newPath := filepath.Join(mariadbDir, cleanName)

				if _, err := os.Stat(newPath); os.IsNotExist(err) {
					if err := os.Rename(oldPath, newPath); err == nil {
						dirName = cleanName
					}
				} else {
					// 乾淨版本的資料夾已存在，直接刪除帶有 -winx64 的殘留資料夾
					os.RemoveAll(oldPath)
					continue
				}
			}

			// 驗證 mariadbd.exe 存在
			mariadbdExe := filepath.Join(mariadbDir, dirName, "bin", "mariadbd.exe")
			if _, err := os.Stat(mariadbdExe); err == nil {
				version := strings.TrimPrefix(dirName, "mariadb-")
				result.MariaDBList = append(result.MariaDBList, ServiceInfo{
					Name:    "mariadb",
					Version: version,
					ExePath: mariadbdExe,
				})
			}
		}
	}

	// 3. 掃描 PHP 版本
	phpDir := filepath.Join(binDir, "php")
	phpMap := make(map[string]PHPVersionInfo) // Key: Major.Minor

	// 檢查 conf/php/php.ini 是否啟用 extension=redis
	iniRedisEnabled := false
	phpIniPath := filepath.Join(baseDir, "conf", "php", "php.ini")
	if iniData, err := os.ReadFile(phpIniPath); err == nil {
		for _, line := range strings.Split(string(iniData), "\n") {
			if active, _ := config.IsPHPIniRedisExtensionLine(line); active {
				iniRedisEnabled = true
				break
			}
		}
	}

	if entries, err := os.ReadDir(phpDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "php-") {
				continue
			}
			// 驗證 php-cgi.exe 存在
			phpCgiExe := filepath.Join(phpDir, entry.Name(), "php-cgi.exe")
			if _, err := os.Stat(phpCgiExe); err == nil {
				version := strings.TrimPrefix(entry.Name(), "php-")
				majorMin := extractMajorMinor(version)

				// 掃描 ext 目錄下的 dll 擴充清單
				var extensions []string
				extDir := filepath.Join(phpDir, entry.Name(), "ext")
				if extEntries, err := os.ReadDir(extDir); err == nil {
					for _, extEntry := range extEntries {
						if !extEntry.IsDir() && strings.HasSuffix(strings.ToLower(extEntry.Name()), ".dll") {
							extensions = append(extensions, extEntry.Name())
						}
					}
				}

				hasRedis := false
				for _, ext := range extensions {
					if strings.EqualFold(ext, "php_redis.dll") {
						hasRedis = true
						break
					}
				}
				redisStatus := "missing_dll"
				if hasRedis {
					if iniRedisEnabled {
						redisStatus = "enabled"
					} else {
						redisStatus = "ini_disabled"
					}
				}

				// 檢查是否已有同次版本的 PHP，若有則保留較新版本
				// 必須用數值分段比較：字串比較會把 "8.4.9" 誤判為比 "8.4.10" 新
				if existing, ok := phpMap[majorMin]; ok {
					if compareVersions(version, existing.Version) > 0 {
						// 記錄舊版本被略過
						result.SkippedPHP = append(result.SkippedPHP, existing.Version)
						// 更新為較新版本
						portBase := calcPHPPortBase(majorMin)
						phpMap[majorMin] = PHPVersionInfo{
							Version:         version,
							ExePath:         phpCgiExe,
							MajorMin:        majorMin,
							PortBase:        portBase,
							PortCount:       3,
							Extensions:      extensions,
							HasRedisDLL:     hasRedis,
							IniRedisEnabled: iniRedisEnabled,
							RedisStatus:     redisStatus,
						}
					} else if compareVersions(version, existing.Version) < 0 {
						// 目前掃描到的比 Map 中的舊
						result.SkippedPHP = append(result.SkippedPHP, version)
					}
				} else {
					portBase := calcPHPPortBase(majorMin)
					phpMap[majorMin] = PHPVersionInfo{
						Version:         version,
						ExePath:         phpCgiExe,
						MajorMin:        majorMin,
						PortBase:        portBase,
						PortCount:       3,
						Extensions:      extensions,
						HasRedisDLL:     hasRedis,
						IniRedisEnabled: iniRedisEnabled,
						RedisStatus:     redisStatus,
					}
				}
			}
		}
	}

	// 將 Map 轉回 Slice
	for _, info := range phpMap {
		result.PHPList = append(result.PHPList, info)
	}

	// 排序：PHP 版本由高到低（數值分段比較，避免字串比較在跨 10 的 patch 上錯位）
	sort.Slice(result.PHPList, func(i, j int) bool {
		return compareVersions(result.PHPList[i].Version, result.PHPList[j].Version) > 0
	})

	// 4. 掃描 HeidiSQL
	heidisqlDir := filepath.Join(binDir, "heidisql")
	if entries, err := os.ReadDir(heidisqlDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "heidisql-") {
				continue
			}
			exePath := filepath.Join(heidisqlDir, entry.Name(), "heidisql.exe")
			if _, err := os.Stat(exePath); err == nil {
				version := strings.TrimPrefix(entry.Name(), "heidisql-")
				result.HeidiSQLList = append(result.HeidiSQLList, ServiceInfo{
					Name:    "heidisql",
					Version: version,
					ExePath: exePath,
				})
			}
		}
	}

	// 5. 掃描 Composer
	composerDir := filepath.Join(binDir, "composer")
	if entries, err := os.ReadDir(composerDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "composer-") {
				continue
			}
			version := strings.TrimPrefix(entry.Name(), "composer-")
			composerPhar := filepath.Join(composerDir, entry.Name(), "composer.phar")
			composerBat := filepath.Join(composerDir, entry.Name(), "composer.bat")
			if _, err := os.Stat(composerPhar); err == nil {
				result.ComposerList = append(result.ComposerList, ServiceInfo{
					Name:    "composer",
					Version: version,
					ExePath: composerPhar,
				})
			} else if _, err := os.Stat(composerBat); err == nil {
				result.ComposerList = append(result.ComposerList, ServiceInfo{
					Name:    "composer",
					Version: version,
					ExePath: composerBat,
				})
			}
		}
	}

	// 6. 掃描 Node 版本
	nodeDir := filepath.Join(binDir, "node")
	if entries, err := os.ReadDir(nodeDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "node-") {
				continue
			}
			npmExe := filepath.Join(nodeDir, entry.Name(), "npm.cmd")
			if _, err := os.Stat(npmExe); err == nil {
				version := strings.TrimPrefix(entry.Name(), "node-")
				result.NodeList = append(result.NodeList, ServiceInfo{
					Name:    "node",
					Version: version,
					ExePath: npmExe,
				})
			}
		}
	}

	// 7. 掃描 Bun 版本
	bunDir := filepath.Join(binDir, "bun")
	if entries, err := os.ReadDir(bunDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "bun-") {
				continue
			}
			bunExe := filepath.Join(bunDir, entry.Name(), "bun.exe")
			if _, err := os.Stat(bunExe); err == nil {
				version := strings.TrimPrefix(entry.Name(), "bun-")
				result.BunList = append(result.BunList, ServiceInfo{
					Name:    "bun",
					Version: version,
					ExePath: bunExe,
				})
			}
		}
	}

	// 8. 掃描 Mailpit 版本
	mailpitDir := filepath.Join(binDir, "mailpit")
	if entries, err := os.ReadDir(mailpitDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "mailpit-") {
				continue
			}
			mailpitExe := filepath.Join(mailpitDir, entry.Name(), "mailpit.exe")
			if _, err := os.Stat(mailpitExe); err == nil {
				version := strings.TrimPrefix(entry.Name(), "mailpit-")
				result.MailpitList = append(result.MailpitList, ServiceInfo{
					Name:    "mailpit",
					Version: version,
					ExePath: mailpitExe,
				})
			}
		}
	}

	// 9. 掃描 Redis 版本
	redisDir := filepath.Join(binDir, "redis")
	if entries, err := os.ReadDir(redisDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				if entry.Name() == "redis-server.exe" {
					redisExe := filepath.Join(redisDir, "redis-server.exe")
					result.RedisList = append(result.RedisList, ServiceInfo{
						Name:    "redis",
						Version: "latest",
						ExePath: redisExe,
					})
				}
				continue
			}
			if strings.HasPrefix(entry.Name(), "redis-") {
				redisExe := filepath.Join(redisDir, entry.Name(), "redis-server.exe")
				if _, err := os.Stat(redisExe); err == nil {
					version := strings.TrimPrefix(entry.Name(), "redis-")
					result.RedisList = append(result.RedisList, ServiceInfo{
						Name:    "redis",
						Version: version,
						ExePath: redisExe,
					})
				}
			}
		}
	}

	// 進行版本排序，確保最新版本排在 Slice 的最前面 (index 0)
	sortServiceList := func(list []ServiceInfo) {
		sort.Slice(list, func(i, j int) bool {
			return compareVersions(list[i].Version, list[j].Version) > 0
		})
	}

	sortServiceList(result.CaddyList)
	if stale := detectStaleServiceVersions(result.CaddyList, false); len(stale) > 0 {
		result.SkippedVersions["caddy"] = stale
	}
	// 只保留最新的 Caddy 版本，避免多個 Caddy 版本同時顯示與啟動造成衝突
	if len(result.CaddyList) > 1 {
		result.CaddyList = result.CaddyList[:1]
	}
	sortServiceList(result.MariaDBList)
	if stale := detectStaleServiceVersions(result.MariaDBList, true); len(stale) > 0 {
		result.SkippedVersions["mariadb"] = stale
	}
	// 只保留最新的 MariaDB 版本，避免多個 MariaDB 版本同時顯示與啟動造成衝突
	if len(result.MariaDBList) > 1 {
		result.MariaDBList = result.MariaDBList[:1]
	}
	sortServiceList(result.ComposerList)
	if stale := detectStaleServiceVersions(result.ComposerList, false); len(stale) > 0 {
		result.SkippedVersions["composer"] = stale
	}
	sortServiceList(result.HeidiSQLList)
	if stale := detectStaleServiceVersions(result.HeidiSQLList, false); len(stale) > 0 {
		result.SkippedVersions["heidisql"] = stale
	}
	sortServiceList(result.NodeList)
	if stale := detectStaleServiceVersions(result.NodeList, false); len(stale) > 0 {
		result.SkippedVersions["node"] = stale
	}
	sortServiceList(result.BunList)
	sortServiceList(result.MailpitList)
	if stale := detectStaleServiceVersions(result.MailpitList, false); len(stale) > 0 {
		result.SkippedVersions["mailpit"] = stale
	}
	if len(result.MailpitList) > 1 {
		result.MailpitList = result.MailpitList[:1]
	}
	sortServiceList(result.RedisList)
	if stale := detectStaleServiceVersions(result.RedisList, false); len(stale) > 0 {
		result.SkippedVersions["redis"] = stale
	}
	if len(result.RedisList) > 1 {
		result.RedisList = result.RedisList[:1]
	}

	if len(result.SkippedPHP) > 0 {
		sort.Slice(result.SkippedPHP, func(i, j int) bool {
			return compareVersions(result.SkippedPHP[i], result.SkippedPHP[j]) > 0
		})
		copied := make([]string, len(result.SkippedPHP))
		copy(copied, result.SkippedPHP)
		result.SkippedVersions["php"] = copied
	}

	// 附上各分支的官方支援狀態，讓 UI 能標示 EOL / 即將停止支援
	result.PHPLifecycle = phpver.All(time.Now())

	return result, nil
}

// extractMajor 從完整版本號中擷取主版本 (如 "2.11.4" → "2")
func extractMajor(version string) string {
	clean := strings.TrimPrefix(version, "v")
	clean = strings.Split(clean, "-")[0]
	parts := strings.SplitN(clean, ".", 2)
	if len(parts) > 0 {
		return parts[0]
	}
	return clean
}

// isNumericVersion 檢查版本號是否為純數字分段格式（排除 "latest" 等相容標籤）
func isNumericVersion(version string) bool {
	if version == "" {
		return false
	}
	parts := strings.Split(version, ".")
	if len(parts) < 2 || len(parts) > 4 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		if _, err := strconv.Atoi(p); err != nil {
			return false
		}
	}
	return true
}

// detectStaleServiceVersions 從已掃描的服務清單中，依分組規則找出同組內已被較新版本取代的舊版本。
// groupByMajorMinor 為 true 時依 Major.Minor 分組（適用不同 LTS 分支如 MariaDB / PHP）；
// 為 false 時依 Major 分組（跨大版本並存如 Composer 1.x 與 2.x，僅清理同 Major 內舊 Minor/Patch）。
func detectStaleServiceVersions(list []ServiceInfo, groupByMajorMinor bool) []string {
	if len(list) < 2 {
		return nil
	}
	versions := make([]string, 0, len(list))
	for _, item := range list {
		versions = append(versions, item.Version)
	}
	return detectStaleVersions(versions, groupByMajorMinor)
}

// detectStaleVersions 純函式版本分組比對：同組僅保留最高版本，其餘標記為可清理舊版並由新到舊排序。
func detectStaleVersions(versions []string, groupByMajorMinor bool) []string {
	groups := make(map[string][]string)
	seen := make(map[string]struct{}, len(versions))

	for _, v := range versions {
		if !isNumericVersion(v) {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}

		var groupKey string
		if groupByMajorMinor {
			groupKey = extractMajorMinor(v)
		} else {
			groupKey = extractMajor(v)
		}
		groups[groupKey] = append(groups[groupKey], v)
	}

	var stale []string
	for _, group := range groups {
		if len(group) < 2 {
			continue
		}
		sort.Slice(group, func(i, j int) bool {
			return compareVersions(group[i], group[j]) > 0
		})
		stale = append(stale, group[1:]...)
	}

	if len(stale) > 1 {
		sort.Slice(stale, func(i, j int) bool {
			return compareVersions(stale[i], stale[j]) > 0
		})
	}
	return stale
}

// extractMajorMinor 從完整版本號中擷取主版本.次版本 (如 "8.2.30" → "8.2")
func extractMajorMinor(version string) string {
	parts := strings.SplitN(version, ".", 3)
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return version
}

// calcPHPPortBase 根據 PHP 主版本.次版本計算 Port 基數
// 規則：3<主版本><次版本>00，例如 PHP 8.2 → 38200，PHP 7.3 → 37300
func calcPHPPortBase(majorMinor string) int {
	parts := strings.SplitN(majorMinor, ".", 2)
	if len(parts) != 2 {
		return 38000 // fallback
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return 38000
	}
	return 30000 + major*1000 + minor*100
}

// GetPHPPorts 取得某個 PHP 版本的所有 Port 列表
func (p *PHPVersionInfo) GetPHPPorts() []int {
	ports := make([]int, p.PortCount)
	for i := range ports {
		ports[i] = p.PortBase + i // 從 0 開始: 38200, 38201, 38202...
	}
	return ports
}

// GetPortRangeStr 取得 Port 範圍的字串表示 (如 "9821-9823")
func (p *PHPVersionInfo) GetPortRangeStr() string {
	ports := p.GetPHPPorts()
	if len(ports) == 0 {
		return ""
	}
	if len(ports) == 1 {
		return fmt.Sprintf("%d", ports[0])
	}
	return fmt.Sprintf("%d-%d", ports[0], ports[len(ports)-1])
}

// compareVersions 比較兩個版本號字串大小 (v1 < v2 回傳 -1，v1 > v2 回傳 1，相等回傳 0)
func compareVersions(v1, v2 string) int {
	clean := func(v string) string {
		v = strings.TrimPrefix(v, "v")
		v = strings.Split(v, "-")[0]
		return v
	}
	v1 = clean(v1)
	v2 = clean(v2)

	p1 := strings.Split(v1, ".")
	p2 := strings.Split(v2, ".")

	for i := 0; i < len(p1) || i < len(p2); i++ {
		var n1, n2 int
		var err error
		if i < len(p1) {
			n1, err = strconv.Atoi(p1[i])
			if err != nil {
				n1 = 0
			}
		}
		if i < len(p2) {
			n2, err = strconv.Atoi(p2[i])
			if err != nil {
				n2 = 0
			}
		}
		if n1 < n2 {
			return -1
		} else if n1 > n2 {
			return 1
		}
	}
	return 0
}
