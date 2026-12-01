# PHP Laravel WebSocket 獨立 Runtime 專案計畫（方案 A）

主題：**新增獨立 `Laravel WebSocket` 專案 Preset（預設 Port `6001`）與 `PHP CLI` Runtime 執行器**。
採**雙專案分離管理**模式（方案 A）：由使用者分別建立一條 `Laravel` 專案負責 `public/` HTTP/PHP-CGI，以及一條 `Laravel WebSocket` 專案負責長駐 WebSocket Server（`php artisan websockets:serve` 或自訂 `reverb:start`）與 Caddy 反向代理。

---

## 1. 背景與架構邊界

### 1.1 雙專案協作模式

在方案 A 下，同一個 Laravel 程式碼目錄可由兩條 WinCMP 專案各自管理生命週期：

1. **Web 網站專案（既有 `laravel` Preset）**
   * 負責一般網頁、API、`/broadcasting/auth` 與 `/laravel-websockets` Dashboard。
   * Caddy 走 `root * <project>/public` + `php_fastcgi`。
2. **WebSocket 服務專案（新增 `laravel_websocket` Preset）**
   * 負責啟動長駐 PHP CLI 進程（預設 `php artisan websockets:serve --port=%PORT%`，預設 Port `6001`）。
   * Caddy 走既有 Runtime 反向代理流程（`reverse_proxy localhost:6001`），自動處理 `wss://` WebSocket Upgrade。
   * 使用者可為其配置獨立子網域（如 `ws.local-app.test`，開箱即用），或僅透過 Runtime 面板管理 `6001` 進程生命週期。

### 1.2 核心設計原則

* **不破壞既有自動偵測**：`laravel_websocket` 不參與（或低於 `laravel` 優先級）目錄自動偵測，避免掃描 Laravel 專案目錄時誤覆蓋一般 `Laravel` 網站類型。
* **新增 `RuntimePHP` (`"php"`)**：支援使用 WinCMP 內建 `bin/php/<ver>/php.exe`（優先預設）或系統 PATH 的 `php`，執行時僅動態注入該 PHP 目錄至子行程 `exec.Cmd.Env` 的 `PATH` 前端，嚴禁修改系統全域 `PATH`。
* **相容 Reverb 與自訂指令**：預設指令模板為 `php artisan websockets:serve --port=%PORT%`，使用者可直接於 UI 改寫（如 `php artisan reverb:start --port=%PORT%`），並通過既有 `sanitizeRuntimeCommand` 安全防注入校驗。
* **完整生命週期與安全清理**：沿用 `internal/process` 的 Job Object 綁定、端口佔用檢查與背景/終端雙模式日誌管理。

---

## 2. UI / UX 設計（ASCII 示意）

### 2.1 編輯／新增專案彈窗（`frontend/src/components/Projects.tsx`）

當專案類型選擇 `Laravel WebSocket` 時，自動切換為 `PHP CLI` Runtime、Port `6001` 並顯示 PHP 版本選擇器：

```text
+-------------------------------------------------------------------+
| 新增 / 編輯專案                                                [X] |
+-------------------------------------------------------------------+
| 專案名稱:  [ local-ws-server                                    ] |
| 網域設定:  [ ws.local-app.test                                  ] |
| 專案路徑:  [ C:\www\my-laravel-app                       ] [瀏覽] |
| 專案類型:  [ Laravel WebSocket                                v ] |
+-------------------------------------------------------------------+
| Runtime 設定                                                      |
| 執行器:    [ PHP CLI                                          v ] |
| 運行模式:  (o) Background (背景日誌)   ( ) Terminal (獨立視窗)      |
| 運行端口:  [ 6001      ]                                          |
|                                                                   |
| [x] 使用 WinCMP 內建環境 (./bin/)                                  |
| PHP 版本:  [ 8.2.36                                           v ] |
|                                                                   |
| 啟動指令:  [ php artisan websockets:serve --port=%PORT%         ] |
|            (可自訂，例如 php artisan reverb:start --port=%PORT%)   |
+-------------------------------------------------------------------+
|                                                 [取消]   [儲存]    |
+-------------------------------------------------------------------+
```

### 2.2 生成之 Caddyfile 行為（無需改動核心分流結構）

因 `IsRuntimeProject = true`，`buildCaddyfileContent` 自動輸出：

```caddy
ws.local-app.test {
    tls internal
    import common_dev
    reverse_proxy localhost:6001
}
```

---

## 3. 技術規格與變更盤點

### 3.1 Preset 定義（`internal/preset/preset.go`）

* 新增常數：
  * `TypeLaravelWebSocket = "laravel_websocket"`
  * `RuntimePHP = "php"`
* 新增 Preset 條目：
  * `ID`: `TypeLaravelWebSocket`
  * `Label`: `"Laravel WebSocket"`
  * `DefaultPort`: `6001`
  * `DefaultRuntime`: `RuntimePHP`
  * `RuntimeOptions`: `[]string{RuntimePHP, RuntimeCustom}`
  * `CommandTemplates`:
    ```go
    map[string]string{
        RuntimePHP: "php artisan websockets:serve --port=%PORT%",
    }
    ```
  * `SupportsBundled`: `true`
  * `IsRuntimeProject`: `true`
  * `DetectPriority`: `95`（僅供手動選取，不於 `DetectProjectPreset` 覆蓋 `TypeLaravel`）
* 同步檢視 `NormalizeProjectType` / `NormalizeRuntimeType` / `BuildStartCommand` 等輔助函式，確保支援 `laravel_websocket` 與 `php`。

### 3.2 Runtime 解析與進程啟動（`bridge.go` & `internal/process/runtime.go`）

1. **`bridge.go` — `StartProjectRuntime`**
   * 當 `resolvedRT == "php"`：
     * `proj.UseWinCMPBin == true`：從 `a.scanRes.PHPList` 比對 `proj.RuntimeVersion`（支援比對 `Version` 或 `MajorMin`，若未指定則取第一個可用版本），將 `filepath.Join(filepath.Dir(phpInfo.ExePath), "php.exe")` 作為 `exePath`，並驗證檔案存在。
     * `proj.UseWinCMPBin == false`：`exePath = "php"`（走系統 PATH）。
2. **`internal/process/runtime.go`**
   * `bundledRuntimeTypes` 加入 `"php": true`，當 `UseWinCMPBin` 啟用時將 `filepath.Dir(exePath)` 注入至子行程 `env` 的 `PATH` 最前端。
   * `buildRuntimeCommand` 新增 `case preset.TypeLaravelWebSocket:`（或透過 `preset.BuildStartCommand` 處理），並正確替換 `%PORT%`、`%HOST%`、`%PROJECT_DIR%`、`%BIN_DIR%`。
   * `CheckRuntimeEnv` / `IsRuntimeTypeNeedEnvCheck`：
     * 當 `project.RuntimeType == "php"` 且 `!project.UseWinCMPBin` 時，執行 `php -v` 檢查系統環境；若 `project.UseWinCMPBin == true` 則跳過系統 PATH 檢查（已由 `bridge.go` 確認內建 `php.exe` 存在）。
   * `StartRuntime` 執行分支：`"php"` 走標準 `cmd.exe` Background / Terminal 啟動流程（綁定 Job Object 與日誌管線）。

### 3.3 設定檔相容性（`internal/config/config.go`）

* 確認 `migrateLegacyNodeFields` 不會誤清 `laravel_websocket` 的 `RuntimeType` 與 `RuntimePort`（目前僅清理 `""`, `"static"`, `"laravel"`, `"php"`，天然相容，需補單元測試確認）。

### 3.4 前端介面與 i18n（`frontend/src/` & `internal/i18n/i18n.go`）

* `frontend/src/components/Projects.tsx`：
  * `projectTypes` 加入 `{ value: 'laravel_websocket', label: t('Laravel WebSocket') }`。
  * `runtimeTypes` 加入 `{ value: 'php', label: t('PHP CLI') }`。
  * `hasBundledRuntime` 與 `shouldDefaultUseWinCMPBin` 支援 `'php'`（檢查 `scanResult?.PHPList`，有內建 PHP 時預設啟用 `use_wincmp_bin`）。
  * 內建版本下拉選單擴充支援 `runtime_type === 'php'`，列出 `scanResult?.PHPList` 之版本號。
  * 專案類型切換處理函式新增 `type === 'laravel_websocket'`：自動套用 `rt = 'php'`、`port = 6001`、預設 PHP 版本與啟動指令。
* 檢查其他顯示 Runtime 標籤或專案類型的元件（如 Runtime 管理面板 / Dashboard），確保正確顯示 `PHP CLI` 與 `Laravel WebSocket`。
* 同步補齊 `internal/i18n/i18n.go` 與 `frontend/src/i18n.ts` 新增字串的繁中 Key 與英文翻譯（不使用 Emoji）。

---

## 4. 實作 Task List

- [x] **Task 1：擴充 Preset 與 Runtime 型別定義**
  - 於 `internal/preset/preset.go` 新增 `TypeLaravelWebSocket` 與 `RuntimePHP`，設定預設 Port `6001` 與 `php artisan websockets:serve --port=%PORT%` 模板。
  - 確認 `Normalize*`、`BuildStartCommand` 與偵測邏輯不會影響既有 `laravel` 專案自動偵測。
- [x] **Task 2：實作 PHP CLI Runtime 執行路徑解析**
  - 於 `bridge.go` 的 `StartProjectRuntime` 支援 `resolvedRT == "php"`（內建 `bin/php/.../php.exe` 與系統 `php` 雙模式）。
- [x] **Task 3：擴充子行程管理與環境隔離**
  - 於 `internal/process/runtime.go` 將 `"php"` 加入 `bundledRuntimeTypes`、`buildRuntimeCommand` 與 `CheckRuntimeEnv`（僅非內建模式檢查系統 `php -v`）。
  - 驗證 `sanitizeRuntimeCommand` 對 `php artisan websockets:serve --port=6001` 與 `php artisan reverb:start --port=8080` 皆正常放行，且阻擋危險中繼字元。
- [x] **Task 4：更新前端專案表單與版本選擇器**
  - 於 `frontend/src/components/Projects.tsx` 加入 `Laravel WebSocket` 專案類型與 `PHP CLI` 執行器選項。
  - 支援 `runtime_type === 'php'` 時選擇 `scanResult.PHPList` 內建 PHP 版本，切換類型時自動帶入 Port `6001` 與預設指令。
  - 檢查其餘前端頁面（Runtime 狀態列／列表標籤）對新類型的顯示相容性。
- [x] **Task 5：補齊前後端 i18n 翻譯**
  - 同步更新 `internal/i18n/i18n.go` 與 `frontend/src/i18n.ts`，確保所有新增文案具備繁中 Key 與英文翻譯且無 Emoji。
- [x] **Task 6：撰寫單元測試與完整驗證**
  - 補齊 `internal/preset`、`internal/process`、`internal/config` 相關單元測試（Preset 查詢、指令組裝、`laravel_websocket` 欄位保留、安全校驗）。
  - 執行 `go test ./...` 與前端 TypeScript / Build 檢查，確認零報錯。

---

## 5. 風險與注意事項

1. **同網域限制**：因採雙專案分離，Caddy 不允許兩個專案宣告完全相同的 Domain；若要啟用 `wss://`，建議為 WebSocket 專案配置獨立子網域（如 `ws.local-app.test`），並於 Laravel `.env` 對應調整 `PUSHER_HOST` / 前端 Echo `wsHost`。
2. **PHP 擴充一致性**：`php.exe`（CLI）讀取的是該 PHP 目錄下的 `php.ini`（或啟動參數指定設定），需確認專案所需的擴充（如 `openssl`、`redis`、`pdo_mysql`）在選定的 PHP 版本中可用。
