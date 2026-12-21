# WinCMP Wails v3 遷移 Phase 1（Spike 探勘）驗證報告

> 驗證日期：2026-12-21  
> 驗證分支：`spike/wails-v3`  
> 驗證環境：Windows 11 專業版（Build 26200, amd64）、Go `1.27.5`、Node.js `v24.22.1`、npm `11.19.1`、WebView2 `159.0.4402.72`  
> Wails v3 鎖定版本：`wails3 v3.1.0` / `github.com/wailsapp/wails/v3 v3.1.0` / `@wailsio/runtime 3.1.0`

本報告對應 [wails_v3_migration_assessment.md](wails_v3_migration_assessment.md) 第 5 節 Phase 1 的 4 項技術不確定點，記錄實測結果、精確量化數據與 Phase 2 正式遷移必須避開的實作地雷。

---

## 總結結論

**Phase 1 四項驗證全部通過，可進入 Phase 2 正式遷移。**

| 驗證項目 | 結果 | 關鍵量化數據 / 備註 |
| :--- | :--- | :--- |
| 1. `wails3` 環境、免 CGO 單檔建置、DPI 與 IL | **通過（含 1 項 `.syso` 地雷已解）** | `CGO_ENABLED=0` 建置通過；單檔 `20.69 MB`（含 syso `20.71 MB`，對比 v2 `20.72 MB`）；`info.json` 需展開版號並使用 `"0409"` 語系碼 |
| 2. `wails3 generate bindings -ts` 全量生成 | **通過** | 1 Service、71 Methods、27 Models 一次生成零報錯；前端 `tsc` 僅 2 類嚴格型別差異（`map` value 帶 `undefined`、指標回傳帶 `null`） |
| 3. `-tags server` 模式與 16 張自動化截圖 | **通過（含 2 項實作要點）** | 完整產出 16/16 張截圖，字體/語系/主題 0 異常，WebSocket `/wails/events` 正常推播；`--capture-readonly` 須一併攔截更新檢查寫盤 |
| 4. `govulncheck` 與 `npm audit` 安全掃描 | **通過** | `wails/v3@v3.1.0` 0 漏洞；`@wailsio/runtime@3.1.0` `npm audit` 0 漏洞 |

---

## 1. 環境、免 CGO 建置、單檔大小、DPI 與完整性等級（IL）

### 1.1 工具鏈與 `wails3 doctor`
- 已將本機 `wails3` 由舊版 `v3.0.0-beta.27` 升級至最新穩定版 `v3.1.0`（`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`）。
- `wails3 doctor` 結果：`SUCCESS Your system is ready for Wails development!`（無任何警告或缺失相依）。

### 1.2 免 CGO 單檔建置與大小對比
在顯式設定 `CGO_ENABLED=0` 下完成桌面版與 headless server 版編譯：

| 建置目標 | 編譯條件 | 檔案大小 | 對比 v2 |
| :--- | :--- | :---: | :---: |
| Wails v2 現有基準 (`build/bin/WinCMP.exe`) | `v2.17.0` | `20.72 MB` (`21,724,160 B`) | 基準 |
| Wails v3 桌面版（未嵌 `.syso`） | `CGO_ENABLED=0`, `-tags production -ldflags "-s -w -H windowsgui" -trimpath` | `20.69 MB` (`21,698,048 B`) | `-0.03 MB` |
| Wails v3 桌面版（含 icon/manifest/version `.syso`） | 同上 + `wails3 generate syso` | `20.71 MB` (`21,720,064 B`) | `-0.01 MB` |
| Wails v3 Server 版 | `CGO_ENABLED=0`, `-tags "production,server" -ldflags "-s -w" -trimpath` | `20.94 MB` (`21,954,048 B`) | `+0.22 MB` |

確認結果：Windows 平台完全不依賴 CGO / GCC / MinGW，產物維持單一獨立 `.exe` 且體積與 v2 持平。

### 1.3 `icacls` Low IL -> Medium IL 行為
- 實測對 `build/bin` 與建置產物執行既有指令：
  - `icacls build/bin /setintegritylevel "(OI)(CI)Medium"`
  - `icacls build/bin/WinCMP.exe /setintegritylevel Medium`
- 校正後標籤正確顯示 `Mandatory Label\Medium Mandatory Level:(NW)`，既有 `Taskfile.yml` 防護邏輯可直接沿用。

### 1.4 實測抓出的地雷：`wails3 generate syso` 不渲染 v2 模板且需 `"0409"` 語系碼
- **現象**：直接將現有 `build/windows/info.json` 與 `build/windows/wails.exe.manifest` 餵給 `wails3 generate syso`，雖然 `permonitorv2` 有嵌入 PE，但檔案屬性 `FileVersion`、`ProductVersion`、`ProductName` 全為空。
- **根因**（核實 `wails/v3@v3.1.0/internal/commands/syso.go` 與 `updatable_build_assets/windows/info.json.tmpl`）：
  1. `wails3 generate syso` 直接讀取靜態 JSON/XML，不做 `{{.Info.ProductVersion}}` 模板展開。
  2. Windows `FileVersionInfo` 需要 `fixed.product_version` 與 `info.0409`（而非 v2 的 `info.0000`）且包含 `FileVersion` 欄位。
- **已驗證解方**：先將 `VERSION` 展開進 `info.json`（採 `"0409"` + `fixed.file_version` / `fixed.product_version`）與 `wails.exe.manifest`（含 `permonitorv2` 與 `version="<ver>.0"`），再執行 `wails3 generate syso`。實測產出 `WinCMP.exe` 的 `VersionInfo` 完整顯示：`FileVersion=2.1.15 | ProductVersion=2.1.15 | ProductName=WinCMP | FileDescription=WinCMP Control Panel`。
- **尚未驗證項**：PerMonitorV2 高 DPI 實際視覺縮放效果（125%/150%/200%）需於 Phase 2 實機開啟桌面視窗目視確認（本次僅驗證 PE 內嵌 manifest 確實包含 `permonitorv2` 與展開後版本號）。

---

## 2. `wails3 generate bindings -ts` 全量生成實測

### 2.1 生成統計
執行 `wails3 generate bindings -ts -d frontend/bindings`：
- 耗時：`3.83s`
- 結果：`Processed: 319 Packages, 1 Service, 71 Methods, 0 Enums, 27 Models, 0 Events`
- Wails v3 生命週期方法（`ServiceStartup`、`ServiceShutdown`）自動排除，未誤生成為前端 RPC。
- 無不支援的 Go 型別，無方法名稱或雜湊（FNV-1a）衝突。
- 原本單一 `frontend/wailsjs/go/models.ts` 拆分為 9 個獨立 package 模組（`wincmp/models.ts` 及 `wincmp/internal/{composer,config,phpver,process,redisexplorer,resource,scanner,updater}/models.ts`）。

### 2.2 前端編譯與型別差異實測
- 安裝 `@wailsio/runtime@3.1.0`，並在 `frontend/vite.config.ts` 加入 `@wailsio/runtime/plugins/vite`（`wails('./bindings')`），與現行 Vite `7.3.8` / TypeScript `5.9.3` 完全相容，`npm run build`（`tsc && vite build`）於 `5.94s` 完成。
- 全量切完 14 支前端檔案後，`tsc --noEmit` 抓出 2 類系統性嚴格型別差異（Phase 2 必改）：
  1. **Go `map[string]T` 映射為 `{ [_ in string]?: T }`**（value 含 `undefined`）：
     - `frontend/src/dependencyUpdates.ts`：`DependencyConfig` 需調整為 `Record<string, DependencyItem | undefined>`。
     - `frontend/src/components/Dashboard.tsx`：`servicesStatus` / `restoringServices` 狀態與快取型別需允許 `boolean | undefined`。
     - `frontend/src/components/Projects.tsx`：`GetServicesStatus()` 回傳值需標準化為 `Record<string, boolean>`。
     - `frontend/src/components/DependencyManager.tsx`：排序存取 `depConfig[k]?.version` 需加上 optional chaining。
  2. **Go 指標回傳 `*T` 映射為 `Promise<T | null>`**：
     - `frontend/src/components/ComposerModal.tsx`：`GetComposerHistory(...).then((page: composer.HistoryPage | null) => ...)`。
- **事件 payload 確認**：核實 `wails/v3@v3.1.0/pkg/application/event_manager.go`，單參數 `app.Event.Emit(name, payload)` 送到前端 `Events.On(name, (ev) => ...)` 時，資料位於 `ev.data`（非陣列）。

---

## 3. `-tags server` 模式與自動化截圖實測

### 3.1 架構驗證結果
Wails v3 `-tags server` 內建：
- `/health` 健康檢查端點（回傳 `{"status":"ok"}`）
- `/wails/custom.js` 與 `/wails/events` WebSocket 事件廣播（前端 `@wailsio/runtime` 自動載入，無須修改 `index.html`）
- `serverWebviewWindow` 全套 no-op 實作（`Show` / `Hide` / `UnMinimise` 不會 panic），僅需以 `//go:build !server` / `//go:build server` 隔離 `tray.go`（`fyne.io/systray`）與 `singleinstance`。
- 內建 loopback Host 檢查與同源保護（`POST /wails/runtime`）。

### 3.2 16 張截圖實測結果
以 `WinCMP-v3-server.exe --capture-readonly`（綁定 `localhost:34115`，`WINCMP_DEV_DIR=build/dev`）驅動 Playwright 完整執行 2 主題（`carbon` -> `dark`, `sketch` -> `sketch`）× 8 頁面：

- **截圖產出**：`16 / 16` 張完成；`fontIssues=0, langIssues=0, themeIssues=0`。
- **WebSocket 即時事件**：連線成功，實測收到 `[update_status, terminal_output, resource_usage, terminal_exit, log]`，涵蓋 `resource_monitor` 數據繪製與 `project_terminal` ConPTY PowerShell 串流。
- **取代 `window.go` 方案驗證成功**：
  - 偏好覆寫與防寫盤：Playwright `page.route('**/wails/runtime*', ...)` 依 FNV-1a 32-bit `methodID`（或 `methodName`）攔截 `GetConfig`（實測攔截 14 次）並阻斷 `Save*`（2 次），搭配後端 `--capture-readonly` 雙重保護。
  - 後端控管（如 MariaDB 啟停）：直接以 `POST /wails/runtime` 傳入 `methodName: "main.App.<Method>"`（Wails v3 `Call.ByName` 協定）即可呼叫，不依賴 `window.go`。

### 3.3 實測抓出的地雷與限制
1. **唯讀模式漏網之魚（已確認並修正於 Spike）**：
   - 首輪實測比對 `build/dev/conf/wincmp.json` SHA-256 時發現檔案被修改；根因為背景 `startUpdateCheckTimer()` -> `performUpdateCheck()` -> `persistUpdateCheckResult()` 將 `last_check_update_time` 寫回硬碟。
   - 解方：`captureReadOnly` 必須同時涵蓋 `SaveConfig`、`SaveQuickSettings`、`saveLastServiceState`、`startUpdateCheckTimer` 與 `restoreUpdateCheckResult`。
2. **`resource_monitor` 畫面差異（預期限制）**：
   - `-tags server` 模式下無內嵌 WebView2 子行程，因此 `UI Window Interface (WebView2)` 卡片會顯示 `0.0% / 0 MB`（其餘 Go Backend 與已啟動核心服務數據正常）。若官網截圖可接受此項，直接採 `-tags server` 最穩定且可納 CI；若堅持顯示真實 WebView2 記憶體，才需改走 WebView2 CDP 方案。
3. **`db_explorer` 第二輪 MariaDB 狀態**：
   - 實測第一輪 `carbon` 成功透過 `Call.ByName('main.App.StartMariaDB', '11.4.14')` 啟動 MariaDB 並截圖；第二輪 `sketch` 時 MariaDB 行程已退出導致未看到 `information_schema`（收尾停止亦回 422 未運行）。Phase 2 重寫 `frontend/scripts/capture.cjs` 時，建議在啟動 MariaDB 後檢查其啟動日誌與埠口衝突，並於兩輪之間確認行程存活。

---

## 4. `govulncheck` 與前端依賴安全掃描

### 4.1 Go 依賴掃描（`govulncheck -show verbose ./...`）
- 掃描範圍：20 個 root packages、15 個模組（Wails v3 相較 v2 大幅精簡間接依賴，移除 `labstack/echo`、`gorilla/websocket`、`leaanthony/*` 等）。
- **Symbol Results**：`0 vulnerabilities`（程式碼不受任何已知漏洞影響）。
- **Wails v3 模組（`github.com/wailsapp/wails/v3@v3.1.0`）**：`0 vulnerabilities`。
- **既有非 Wails 間接依賴備註**：Package Results 檢出 1 筆既有告警 `GO-2026-4503`（`filippo.io/edwards25519@v1.1.0`，由 `go-sql-driver/mysql` 帶入，未命中呼叫路徑，已修復於 `v1.1.1`），建議於 Phase 2 或日常維護順手升至 `v1.1.1`。

### 4.2 前端依賴掃描（`npm audit`）
- 安裝 `@wailsio/runtime@3.1.0` 後執行 `npm audit`：`found 0 vulnerabilities`。

---

## 5. 給 Phase 2 正式遷移的實作備忘

1. **鎖定版本**：Go 端鎖定 `github.com/wailsapp/wails/v3@v3.1.0`（或屆時最新穩定版），CI 與前端 `@wailsio/runtime` 採精確同版號對齊。
2. **Windows `.syso` 管線**：`Taskfile.yml` 與 `scripts/release.js` 在 `go build` 前動態將 `VERSION` 寫入展開版 `info.json`（語系 `"0409"`）與 `wails.exe.manifest`（`permonitorv2`），呼叫 `wails3 generate syso`，編譯後立即清除根目錄 `.syso`。
3. **建置前順序**：`wails3 generate bindings -ts` -> `npm run build`（Vite + `@wailsio/runtime/plugins/vite`）-> `wails3 generate syso` -> `CGO_ENABLED=0 go build -tags production` -> `icacls` Medium IL 校正。
4. **保留自研模組**：維持 `internal/singleinstance`、`internal/updater` 與首版 `fyne.io/systray`（加 `//go:build !server` 隔離），不與核心遷移混改。
5. **測試覆蓋**：所有 Go 單元測試（`go test -count=1 ./...`）於 Wails v3 底座下全數通過。
