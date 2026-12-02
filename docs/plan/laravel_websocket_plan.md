# PHP Laravel WebSocket 混合型專案計畫（方案 B）

主題：**新增單一混合型 `Laravel WebSocket` 專案 Preset（預設 Port `6001`）與 `PHP CLI` Runtime 執行器**。
採**單一專案混合管理**模式（方案 B）：在同一條 WinCMP 專案內，同時驅動 **Caddy HTTP/PHP-CGI（`public/`）** 與 **長駐 WebSocket Server（`php artisan websockets:serve` 或自訂 `reverb:start`）**，並自動產生路徑分流 Caddyfile，開箱即用同網域 `wss://` 連線。

---

## 1. 背景與架構邊界

### 1.1 單一混合專案協作模式

在方案 B 下，一個 `laravel_websocket` 專案同時具備兩種能力：

1. **HTTP / PHP-CGI 服務（Caddy `handle` 預設分流）**
   * 處理一般網頁、API、`/broadcasting/auth` 與 `/laravel-websockets` Dashboard。
   * `GetProjectRoot` 自動將根目錄對齊至 `<project>/public`，Caddy 走 `root * <project>/public` + `import phpXX` + `import static_site`。
2. **長駐 WebSocket Server 進程（`PHP CLI` Runtime）**
   * 負責啟動長駐 PHP CLI 進程（預設 `php artisan websockets:serve --port=%PORT%`，預設 Port `6001`）。
   * Caddy 針對 `/app/*` 與 `/apps/*` 轉發至 `127.0.0.1:6001`，自動處理 `wss://` WebSocket Upgrade。
   * 共用專案的 `PHP 執行版本`（`php_version`），確保 Web PHP-CGI、WebSocket CLI 與 Composer 使用一致的 PHP 版本。

### 1.2 核心設計原則

* **不破壞既有自動偵測**：`laravel_websocket` 不參與（或低於 `laravel` 優先級）目錄自動偵測，避免掃描一般 Laravel 專案時誤覆蓋 `Laravel`。
* **PHP CLI 環境與 `PHPRC` 隔離**：支援 WinCMP 內建 `bin/php/<ver>/php.exe`（優先預設）或系統 PATH 的 `php`；使用內建 PHP 時，除了動態注入 `binDir` 至子行程 `PATH` 前端，並透過 `config.PreparePHPCLIRuntimeDir` 注入 `PHPRC`，確保載入 `conf/php/php.ini` 與擴充模組（如 `curl`、`openssl`），嚴禁修改系統全域 `PATH`。
* **相容 Reverb 與自訂指令**：預設指令模板為 `php artisan websockets:serve --port=%PORT%`，使用者可直接於 UI 改寫（如 `php artisan reverb:start --port=%PORT%`），並通過既有 `sanitizeRuntimeCommand` 安全防注入校驗。

---

## 2. UI / UX 設計（ASCII 示意）

### 2.1 編輯／新增專案彈窗（`frontend/src/components/Projects.tsx`）

選擇 `Laravel WebSocket` 時，同時顯示「PHP 執行版本」與「Runtime 運行細節設定（Port 6001 / PHP CLI）」：

```text
+-------------------------------------------------------------------+
| 新增 / 編輯專案                                                [X] |
+-------------------------------------------------------------------+
| 專案名稱:  [ pg-socket                                          ] |
| 網域設定:  [ local-ws.plotioglobal.xyz                          ] |
| 專案路徑:  [ C:\www\pg_socket                            ] [瀏覽] |
| 專案類型:  [ Laravel WebSocket            v ]  執行器: [ PHP CLI v] |
| PHP 版本:  [ PHP 8.2 (偵測到 8.2.36)                          v ] |
+-------------------------------------------------------------------+
| Runtime 運行細節設定                                              |
| 執行 Port: [ 6001      ]    運行模式: [ 背景執行 (Background)  v ] |
| [x] 使用 WinCMP 內建執行檔 (Bundled Runtime)                      |
| 啟動指令:  [ php artisan websockets:serve --port=%PORT%         ] |
+-------------------------------------------------------------------+
|                                                 [取消]   [儲存]    |
+-------------------------------------------------------------------+
```

### 2.2 生成之 Caddyfile 行為

`buildCaddyfileContent` 針對 `laravel_websocket` 自動輸出路徑分流設定：

```caddy
local-ws.plotioglobal.xyz {
    tls internal
    import common_dev
    handle /app/* {
        reverse_proxy 127.0.0.1:6001
    }
    handle /apps/* {
        reverse_proxy 127.0.0.1:6001
    }
    handle {
        root * C:/www/pg_socket/public
        import php82
        import static_site
    }
}
```

---

## 3. 實作 Task List

- [x] **Task 1：擴充 Preset 與 Runtime 型別定義**
  - 於 `internal/preset/preset.go` 新增 `TypeLaravelWebSocket` 與 `RuntimePHP`，設定預設 Port `6001` 與 `php artisan websockets:serve --port=%PORT%` 模板。
- [x] **Task 2：實作 PHP CLI Runtime 路徑解析與 PHPRC 注入**
  - 於 `bridge.go` 的 `StartProjectRuntime` 支援 `resolvedRT == "php"`（`laravel_websocket` 優先沿用專案 `PHPVersion` 解析內建 `php.exe`）。
  - 於 `internal/process/runtime.go` 將 `"php"` 加入 `bundledRuntimeTypes`、`buildRuntimeCommand` 與 `CheckRuntimeEnv`，並於使用內建 PHP 時透過 `config.PreparePHPCLIRuntimeDir` 注入 `PHPRC`。
- [x] **Task 3：實作 Caddyfile WebSocket 分流與 `public/` 根目錄對齊**
  - 於 `internal/config/config.go` 的 `GetProjectRoot` 納入 `laravel_websocket` 自動對齊 `public/`。
  - 於 `bridge.go` 的 `buildCaddyfileContent` 針對 `laravel_websocket` 生成 `/app/*` 與 `/apps/*` 反向代理 + 預設 PHP-CGI `handle` 區塊。
- [x] **Task 4：更新前端專案表單與共用 PHP 版本**
  - 於 `frontend/src/components/Projects.tsx` 加入 `Laravel WebSocket` 專案類型與 `PHP CLI` 執行器，保留 `php_version` 欄位、列表標籤與 Composer 入口。
- [x] **Task 5：補齊前後端 i18n 翻譯**
  - 同步更新 `internal/i18n/i18n.go` 與 `frontend/src/i18n.ts`。
- [x] **Task 6：撰寫單元測試與完整驗證**
  - 補齊 `internal/preset`、`internal/process`、`internal/config` 與 `buildCaddyfileContent` 單元測試，執行 `go test ./...` 與 `npx tsc --noEmit` 驗證零報錯。
