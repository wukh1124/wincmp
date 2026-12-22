# WinCMP 升級 Wails v3 可行性與影響評估報告

> 評估基準日期：2026-12-21  
> 評估對象版本：WinCMP `v2.1.15`（`go 1.27.5` / `github.com/wailsapp/wails/v2 v2.17.0`）

本文件針對 Wails v2 進入維護期（2027 年 4 月停止一般 Bug 修復）的背景，核實 Wails v3 官方發佈現況，全面盤點 WinCMP 專案的 Wails v2 耦合點，並整理升級所需的準備工作、隱藏地雷、架構取捨與分階段遷移路線圖。

---

## 1. 核心結論與升級建議

### 1.1 是否建議準備升級 Wails v3？

**建議：應該現在開始準備，並排程於 2027 年 Q1（2027-04-26 之前）完成正式遷移；但不建議「直接一步硬切」。**

關鍵判斷依據如下：

1. **時間窗明確且緊迫度適中**：Wails v3.0.0 已於 **2026-10-26** 正式發佈，Wails v2 同日進入 6 個月維護期——**2027-04-26 起停止 Bug 修復與接受 Bug-fix PR**（此後僅剩重大資安修補）。截至 2026-12-21，距離截止日約剩 4 個月。
2. **Wails v3 已跨過 Alpha/Beta 門檻**：目前處於穩定版演進期（v3.0.0 -> v3.1.0，2026-12 起採每兩週一次小版本發佈節奏）。相較於 2025 年前的不確定性，現在升級的 API 穩定度風險已大幅降低。
3. **WinCMP 核心業務層零耦合，但「周邊地雷」不少**：`internal/` 下全部核心模組完全不依賴 Wails，Go 版本（`1.27.5`）也已符合 v3 最低要求（`1.26+`）；真正的高風險點集中在**前端老化工具鏈（Vite 3 / TS 4.6）**、**隱藏的 `window.go` / `window.runtime` 全域存取**、**事件 Payload 結構變更（`event.data`）**，以及**依賴 `localhost:34115` 的 Playwright 自動化截圖管線**。
4. **與 macOS 跨平台規劃高度互補**：若後續推進 `docs/macos_porting_feasibility_and_roadmap.md`，直接在 Wails v3（原生 SystemTray、多視窗、現代化綁定）底座上開發，可避免在 v2 上實作後又重寫一次。

### 1.2 策略比較

| 策略選項 | 優點 | 風險與代價 | 建議度 |
| :--- | :--- | :--- | :--- |
| **A. 分階段準備 + 2027 Q1 遷移（推薦）** | 先在 v2 上消除前端工具鏈與 `window.go` 債，降低正式切換時的除錯變數；避開 2027-04-26 EOL 門檻 | 需橫跨 2–3 個小版本分步推進 | **強烈推薦** |
| **B. 立刻單一分支硬切 v3** | 一次到位 | 同時面對 Go API 重構、Vite/TS 跨大版升級、事件解包與截圖腳本失效，回歸風險高 | 不建議 |
| **C. 繼續停留在 v2 直到出現問題** | 短期零成本 | 2027-04-26 後若遇新版 Windows 11 / WebView2 / Go 相容性 Bug 將無官方修復，屆時被迫緊急搶修 | 不建議 |

---

## 2. Wails 框架現況與官方政策核實（截至 2026-12）

| 項目 | 核實狀態 | 對 WinCMP 的意義 |
| :--- | :--- | :--- |
| **Wails v2 生命週期** | 自 2026-10-26 進入 Maintenance Mode；停止新功能 PR；**Bug 修復截止日為 2027-04-26**；之後僅提供重大資安更新 | 現行 `v2.17.0` 短期無立即中斷風險，但 2027 Q2 起面臨維護斷層 |
| **Wails v3 穩定版現況** | `v3.0.0`（2026-10-26）已發佈正式版；`v3.1.0`（2026-11-01）推出實驗性 CGO-free（Linux/macOS）與 Wake 建置管線；2026-12 起採每兩週一次（fortnightly）穩定小版本節奏 | 可鎖定穩定版號（如 `v3.1.x` 或遷移當時最新穩定版），避免使用 nightly 或實驗性旗標 |
| **Go 版本需求** | Wails v3 要求 **Go 1.26+** | WinCMP 目前已使用 `go 1.27.5`，**免升 Go 版本** |
| **Windows 編譯與執行依賴** | Windows 平台預設**不需 CGO**（純 Go + WebView2 Runtime），無需安裝 GCC/MinGW；產物維持單一獨立 `.exe`（基準約 10–15 MiB） | 維持 WinCMP 綠色免安裝單檔散佈與現有 GitHub Actions `windows-latest` CI 優勢 |
| **建置系統動向** | 正式預設為 `Taskfile.yml` + `build/config.yml`；`v3.1.0` 引入的 **Wake（`wails.yaml`）** 目前仍屬 `WAILS_EXP_USE_WAKE=1` 實驗性質 | **現階段不應依賴 Wake**，建議沿用穩定 `Taskfile` 模式並整合進 WinCMP 現有 `Taskfile.yml` |
| **Wails v3 核心新能力** | 多視窗、原生 `app.SystemTray` 與原生選單、模組化 Services、獨立 `@wailsio/runtime` npm 套件、`-tags server` 純 HTTP 測試模式、內建 Updater | 可為 WinCMP 帶來原生托盤替代方案、改善 Playwright 截圖測試架構、並為拆分 71 支 RPC 提供結構空間 |

---

## 3. WinCMP 現有 Wails v2 耦合面全量盤點

透過全庫掃描確認，WinCMP 的架構分層良好：**`internal/` 底下所有業務與系統套件（`process`, `scanner`, `preset`, `detect`, `hosts`, `terminal`, `composer`, `updater`, `singleinstance`, `redisexplorer`, `resource`, `config`, `i18n`, `phpver`）與現有 Go 單元測試（`app_test.go`, `bridge_websocket_test.go`）皆為零 Wails 耦合。**

實際受影響的耦合面如下：

### 3.1 影響規模總覽

| 層級 | 受影響範圍 | 量化統計 | 改動難度 |
| :--- | :--- | :--- | :--- |
| **Go 後端** | `main.go`, `app.go`, `bridge.go`, `composer_bridge.go`, `downloader_bridge.go`, `tray.go` | 6 支根目錄 `.go` 檔、27 處 `runtime.*` 呼叫、1 處 `wails.Run` | 中等 |
| **Go-TS RPC 契約** | `frontend/wailsjs/go/main/App.d.ts`, `models.ts` | 71 個匯出方法、9 個 Model namespaces | 中等（自動生成，主要調整 import 路徑與型別寫法） |
| **前端 React / Store** | `frontend/src/` 下 14 支 `.ts/.tsx` 檔 | 12 種事件監聽、6 處 `BrowserOpenURL`、1 處 `ClipboardSetText`、**5 支檔含隱性 `window.go` / `window.runtime` 存取** | 中高（隱性存取與 `event.data` 容易漏改） |
| **前端工具鏈** | `frontend/package.json`, `vite.config.ts`, `tsconfig.json` | 現行 Vite `3.0.7`、TS `4.6.4`、無 `@wailsio/runtime` | 中高（需先升前端建置鏈） |
| **自動化截圖** | `scripts/capture.js`, `frontend/scripts/capture.cjs` | 硬編碼 `localhost:34115` 與 `window.go.main.App` 代理攔截 | 高（需重設計執行機制） |
| **建置、CI 與打包** | `wails.json`, `Taskfile.yml`, `build/windows/*`, `scripts/release.js`, `.github/workflows/release.yml` | 5 類建置設定與腳本 | 中等 |
| **文件與規範** | `AGENTS.md`, `readme.md`, `docs/How to release new version.md`, `.agents/skills/wincmp-release/SKILL.md` | 4 處開發與發布指引 | 低 |

### 3.2 Go 端 Wails Runtime API 使用清單

| v2 API | 呼叫檔案與位置 | 次數 | v3 對應寫法 |
| :--- | :--- | :---: | :--- |
| `wails.Run(&options.App{...})` | `main.go:75` | 1 | `application.New(...)` + `app.Window.NewWithOptions(...)` + `app.Run()` |
| `runtime.EventsEmit` | `app.go` (4)、`bridge.go` (11)、`composer_bridge.go` (2)、`downloader_bridge.go` (1) | 18 | `app.Event.Emit(name, data)` |
| `runtime.WindowShow` | `app.go:275,288`、`bridge.go:2040`、`tray.go:42` | 4 | `mainWin.Show()` |
| `runtime.WindowUnminimise` | `app.go:276` | 1 | `mainWin.UnMinimise()` |
| `runtime.WindowHide` | `app.go:342` | 1 | `mainWin.Hide()` |
| `runtime.OpenDirectoryDialog` | `bridge.go:1025` | 1 | `app.Dialog.OpenFile().SetTitle(...).CanChooseDirectories(true).CanChooseFiles(false).PromptForSingleSelection()` |
| `runtime.Quit` | `bridge.go:1572`、`tray.go:77` | 2 | `app.Quit()` |

### 3.3 自訂推送事件全清單（共 12 種）

| 事件名稱 | Go 發送端 | 前端監聽端 |
| :--- | :--- | :--- |
| `log` | `app.go:528` | `logStore.ts:146`, `TerminalLogs.tsx:149` |
| `resource_usage` | `app.go:613` | `App.tsx:254` |
| `update_available` | `app.go:1061` | `App.tsx:274` |
| `update_status` | `app.go:1092`, `bridge.go:1889` | `App.tsx:275` |
| `update_progress` | `bridge.go:1928,1940,1950,1991` | `updateStore.ts:70` |
| `services_status_changed` | `bridge.go:296` | `Dashboard.tsx:159`, `Projects.tsx:245` |
| `hosts_update_failed` | `bridge.go:885,910` | `App.tsx:304` |
| `terminal_output` | `bridge.go:1493` | `ProjectTerminal.tsx:137` |
| `terminal_exit` | `bridge.go:1505` | `ProjectTerminal.tsx:138` |
| `composer_output` | `composer_bridge.go:98` | `ComposerModal.tsx:358` |
| `composer_exit` | `composer_bridge.go:106` | `ComposerModal.tsx:375` |
| `dependency_progress` | `downloader_bridge.go:594` | `DependencyManager.tsx:210` |

### 3.4 前端受影響檔案清單（共 14 支）

- `frontend/src/App.tsx`（`EventsOn`, `BrowserOpenURL`, 8 支 RPC）
- `frontend/src/phpLifecycle.ts`（`models` 型別 `phpver`）
- `frontend/src/components/ComposerModal.tsx`（`EventsOn`, `BrowserOpenURL`, RPC, `composer` model）
- `frontend/src/components/Dashboard.tsx`（`EventsOn`, RPC, models, 含 `window.go` 隱性呼叫）
- `frontend/src/components/DBExplorer.tsx`（RPC, 含 4 個 Redis `window.go` 隱性呼叫）
- `frontend/src/components/DependencyManager.tsx`（`EventsOn`, `BrowserOpenURL`, RPC, 含 `window.go` 與 `window.runtime.ClipboardSetText`）
- `frontend/src/components/Projects.tsx`（`EventsOn`, `BrowserOpenURL`, RPC）
- `frontend/src/components/ProjectTerminal.tsx`（`EventsOn`, RPC）
- `frontend/src/components/Settings.tsx`（RPC）
- `frontend/src/components/TerminalLogs.tsx`（`EventsOn`, RPC, 含 `window.go` 隱性檢查）
- `frontend/src/components/VersionUpdate.tsx`（`BrowserOpenURL`）
- `frontend/src/components/logStore.ts`（`EventsOn`, RPC, 含 `window.runtime` 就緒輪詢）
- `frontend/src/components/resourceStore.ts`（RPC）
- `frontend/src/components/updateStore.ts`（`EventsOn`, RPC）

---

## 4. Wails v3 升級的 9 大核心影響與隱藏地雷

### 4.1 Go 啟動流程、Service 模型與視窗生命週期重構（影響：高）

Wails v3 將單一 `wails.Run(&options.App{...})` 拆分為「建立 App -> 註冊 Service -> 建立 Window -> 註冊 Window Hook -> 啟動 Run」，且不再透過 `ctx context.Context` 呼叫 `runtime.*`，改由 `App` 持有 `*application.App` 與主視窗 `*application.WebviewWindow`。

主要對應重點：

- **Service 註冊與生命週期**：
  - `App` 實作 `ServiceStartup(ctx context.Context, options application.ServiceOptions) error` 與 `ServiceShutdown() error`，取代 v2 的 `OnStartup` / `OnShutdown`。
  - 初期遷移建議**維持單一 `App` Service**（先讓 71 支 RPC 保持單一服務路徑），待穩定後再考慮按領域拆分，大幅縮小首波變更面積。
- **視窗選項與關閉攔截**：
  - `StartHidden: true` -> `WebviewWindowOptions{ Hidden: true }`。
  - `OnBeforeClose: app.beforeClose` -> `mainWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) { ... })`，最小化到托盤時呼叫 `e.Cancel()` 與 `mainWin.Hide()`。
- **容易踩到的顏色 Alpha 陷阱**：
  - 現有 `main.go:86` 寫為 `BackgroundColour: &options.RGBA{R: 27, G: 38, B: 54, A: 1}`。在 v3 中 `application.RGBA` 的 Alpha 範圍為 `0–255`（應改用 `application.NewRGB(27, 38, 54)` 或 `A: 255`），若直接照搬 `A: 1` 會導致視窗背景近乎全透明。
- **靜態資源掛載**：
  - v2 `AssetServer: &assetserver.Options{ Assets: assets }` -> v3 `Assets: application.AssetOptions{ Handler: application.AssetFileServerFS(assets) }`。

### 4.2 前端事件 Payload 結構破壞性變更（影響：極高・靜默失效地雷）

這是遷移前端最容易發生**編譯通過、執行期壞掉**的地方：

- **v2 寫法**：回呼直接拿到資料本體。
  ```ts
  import { EventsOn } from '../../wailsjs/runtime/runtime';
  const unsub = EventsOn('log', (data: any) => { console.log(data.category); });
  ```
- **v3 寫法**：改自 `@wailsio/runtime` 匯入 `Events`，回呼收到的是 `WailsEvent` 包裝物件，**實際資料在 `event.data`**。
  ```ts
  import { Events } from '@wailsio/runtime';
  const unsub = Events.On('log', (event) => {
    const data = event.data;
    console.log(data.category);
  });
  ```
- **高危點**：`logStore.ts`, `updateStore.ts`, `Dashboard.tsx`, `Projects.tsx` 等多處 callback 參數型別為 `any`，若漏拆 `.data`，`tsc` 不會報錯，但所有即時狀態、進度條、終端輸出與日誌會全部失靈。
- **規範延續**：Wails v3 的 `Events.Off(eventName)` 同樣會清除該事件名下**全部**監聽器。`AGENTS.md` §3.1「全面禁用 `EventsOff`、一律呼叫 `Events.On` 回傳的 `unsubscribe`」在 v3 依然必須嚴格遵守。
- **其他 Runtime API 改名**：
  - `BrowserOpenURL(url)` -> `Browser.OpenURL(url)`（自 `@wailsio/runtime` 匯入）。
  - `ClipboardSetText(text)` -> `Clipboard.SetText(text)`（自 `@wailsio/runtime` 匯入）。

### 4.3 `window.go` 與 `window.runtime` 全域物件全面消失（影響：極高・靜默失效地雷）

Wails v3 前端全面轉向 ES Modules 綁定與 `@wailsio/runtime`，**不再掛載 `window.go.main.App` 與 `window.runtime`**。全庫實碼掃描共抓出 **5 支前端原始碼檔案**存在直接存取，遷移前必須全數清除：

| 檔案與行號 | 現有 v2 隱性寫法 | 升級 v3 後的後果 | 建議修正方式（在 v2 即可先修） |
| :--- | :--- | :--- | :--- |
| `frontend/src/components/logStore.ts:132` | `if (!(window as any).runtime) { setTimeout(...); return; }` | **日誌模組陷入無窮輪詢，永遠無法初始化與顯示日誌** | 移除 `window.runtime` 輪詢，直接初始化並綁定事件 |
| `frontend/src/components/DBExplorer.tsx:543-634` | `(window as any).go?.main?.App?.RedisPing` / `RedisGetDBList` / `RedisScanKeys` / `RedisGetKeyDetail` | **整個 Redis 快取瀏覽器靜默失效（永遠顯示未啟動）** | 改由標準 bindings import 匯入這 4 個方法 |
| `frontend/src/components/Dashboard.tsx:288-289` | `(window as any).go?.main?.App?.EnablePHPRedisExtension()` | 點擊啟用 PHP Redis 擴充無反應 | 改由標準 bindings import 匯入 `EnablePHPRedisExtension` |
| `frontend/src/components/DependencyManager.tsx:340-341` | `(window as any).go?.main?.App?.EnablePHPRedisExtension()` | 安裝完 php_redis 後無法自動啟用 `php.ini` | 同上，改由標準 bindings import |
| `frontend/src/components/DependencyManager.tsx:267-268` | `(window as any).runtime?.ClipboardSetText(url)` | 複製下載連結功能失效 | 先改為標準 runtime import，升 v3 時對應 `Clipboard.SetText` |
| `frontend/src/components/TerminalLogs.tsx:198` | `if ((window as any).go?.main?.App?.GetCategoryLogFilePath)` | 開啟分類日誌路徑判斷條件永遠為假 | 檔案第 4 行已 import `GetCategoryLogFilePath`，直接呼叫即可 |

### 4.4 前端工具鏈過舊與 Bindings 生成方式改變（影響：中高）

- **工具鏈落差**：`frontend/package.json` 目前鎖定在 `vite: ^3.0.7`、`@vitejs/plugin-react: ^2.0.1`、`typescript: ^4.6.4`（而 Tailwind CSS 已升至 `^4.3.0`）。Wails v3 的 `@wailsio/runtime`（含 `@wailsio/runtime/plugins/vite`）與生成的 TypeScript bindings 面向現代 ESM 與 TypeScript 5.x / Vite 5–6+ 生態。
- **建議先單獨升級前端建置鏈**：在停留於 Wails v2 時，先將 `typescript` 升至 `5.x`、`vite` 升至 `5.x` 或 `6.x`、`@vitejs/plugin-react` 升至 `4.x`（React 18.2 本身不需大改），先確保 `npm run build` 與現有介面完全正常，避免和 Wails v3 變更糾纏在一起除錯。
- **Bindings 路徑與模型結構**：
  - 產出位置從 `frontend/wailsjs/` 改為 `frontend/bindings/`（透過 `wails3 generate bindings -ts` 產生）。
  - `frontend/vite.config.ts` 需加入 `@wailsio/runtime/plugins/vite` 並設定 `server.port: Number(process.env.WAILS_VITE_PORT) || 9245` 與 `strictPort: true`。
  - `tsconfig.json` 需確認 `include` 與路徑解析可涵蓋新生成的 `bindings/` 目錄。

### 4.5 開發模式目錄隔離偵測失效風險（影響：高）

`app.go:97-108` 目前透過判斷執行檔是否在 `build/bin/` 且專案根目錄存在 `wails.json`，決定將開發期 `a.baseDir` 隔離至 `build/dev/`：

```go
if strings.EqualFold(binDirName, "bin") && strings.EqualFold(buildDirName, "build") {
    wailsJSON := filepath.Join(projectRoot, "wails.json")
    if _, statErr := os.Stat(wailsJSON); statErr == nil {
        devDir := filepath.Join(projectRoot, "build", "dev")
        ...
    }
}
```

升級 Wails v3 後，`wails.json` 會被移除（改為 `build/config.yml`），且 `wails3 dev` 的二進位位置與啟動方式可能變動。若未同步修改此段判斷，開發模式執行時將**直接把 `conf/`、`logs/`、`data/` 寫入專案原始碼根目錄**。

- **解方**：改用更穩固的判定方式（擇一或併用）：
  1. 偵測專案根目錄標記檔改用 `go.mod` + `build/config.yml`（或專屬 `//go:build dev` 編譯旗標）；
  2. 在 `Taskfile.yml` 的 `run-dev` 任務顯式注入環境變數（如 `WINCMP_DEV_DIR=build/dev`），由 `app.go` 優先讀取。

### 4.6 Playwright 自動化截圖管線中斷（影響：高）

`scripts/capture.js` 與 `frontend/scripts/capture.cjs` 是發布流程（`wincmp-release` Skill）與官網更新的核心依賴，但目前與 Wails v2 高度綁定：

1. 硬編碼連線至 `http://localhost:34115`（Wails v2 `wails dev` 的內建瀏覽器橋接埠）。
2. 在 Playwright `addInitScript` 中用 `Object.defineProperty(window, 'go', ...)` 攔截 `GetConfig`、`SaveQuickSettings`、`SaveConfig`，避免截圖把字體/語系寫回開發機設定檔。
3. 在 `ensureMariaDB()` 與收尾清理中，直接透過 `window.go.main.App` 呼叫 `IsMariaDBRunning`、`StartMariaDB`、`StopMariaDB`、`GetScanResult`、`QueryDatabases`。

在 Wails v3 中，`34115` 瀏覽器模式與 `window.go` 皆不復存在（`wails3 dev` 的 `9245` 僅為純 Vite 伺服器，直接用外部 Chromium 開啟沒有 Go 後端連線）。

**可行重構方案對比**：

| 方案 | 實作方式 | 優點 | 注意事項 |
| :--- | :--- | :--- | :--- |
| **方案 1：Wails v3 `-tags server` 模式（推薦）** | 以 `go run -tags server .` 啟動純 HTTP 伺服器供 Playwright 連線；截圖腳本改用 Playwright `page.route` 攔截 `/wails/runtime`（或後端支援 `--capture-readonly` 旗標禁止寫回 `conf/wincmp.json`），並改用 `wails.Call.ByName` 控管 MariaDB | 與現有 headless Chromium 流程最接近、免開實體視窗、未來可無痛擴充為完整 CI E2E 測試 | 需在 `app.go` 針對 `//go:build server` 略過 `tray.go` 與 Windows 視窗顯示呼叫，並實測 `-tags server` 下的事件推播 |
| **方案 2：WebView2 CDP 連線** | 以 `--remote-debugging-port` 啟動桌面版並由 Playwright `chromium.connectOverCDP` 接管，搭配後端 `--capture-mode` 只讀旗標 | 畫面與真實 WebView2 100% 一致 | 視窗尺寸、DPI 縮放與 headless 執行較難控制 |

### 4.7 建置系統、`Taskfile.yml` 與 CI/CD 調整（影響：中高）

1. **`Taskfile.yml` 整合與衝突避免**：
   - Wails v3 預設模板會在根目錄生成自己的 `Taskfile.yml` 並引用 `build/windows/Taskfile.yml`。**切勿直接用 `wails3 init` 覆蓋 WinCMP 現有 `Taskfile.yml`**。
   - WinCMP 既有的保護邏輯必須完整保留：
     - **Low IL -> Medium IL 完整性校正**（`icacls ... /setintegritylevel Medium`）：Wails v3 仍使用 WebView2，若建置產物繼承 Low IL，WebView2 建立 Controller 仍會以 `8000ffff` 閃退。
     - 建置前檢查正式版 `WinCMP.exe` 是否運行中。
     - 動態讀取 `VERSION` 並透過 `-ldflags "-s -w -X main.AppVersion=v..."` 注入版號（同時可補上 `-trimpath` 防止洩漏本機路徑）。
2. **Windows 資源檔遷移**：
   - `build/windows/wails.exe.manifest`（含 `permonitorv2` DPI 設定）、`build/windows/info.json` 與 `build/windows/icon.ico` 需依 Wails v3 `build/config.yml` 與 `wails3 generate syso` 規格對齊，確認最終 `.exe` 的圖示、高 DPI 縮放與檔案屬性版本號皆無退化。
3. **CI（`.github/workflows/release.yml`）與 `scripts/release.js`**：
   - `.github/workflows/release.yml` 第 45 行需將 `go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.0` 替換為**鎖定精確穩定版號**的 `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.x.y`（遵循零信任供應鏈原則，不寫 `@latest`）。
   - `scripts/release.js`（已由舊版 `bat/release.ps1` 遷移為純 Node.js 腳本）內建 `wails build -clean -ldflags ... -o wincmp.exe`，待 Phase 2 切換時集中調整 `buildWailsRelease()` 對接 `wails3` 即可，無需維護雙套腳本。

### 4.8 內建能力取捨：哪些該換、哪些「絕對不要換」

Wails v3 內建了 `SingleInstance`、`SystemTray`、`Updater`，但對照 WinCMP 實碼後，切忌為了用新功能而盲目替換：

| 模組 | WinCMP 現況 | 建議決策 | 理由 |
| :--- | :--- | :--- | :--- |
| **`SingleInstance`** | 自研 `internal/singleinstance`（Windows Named Mutex + Unix Socket + 兄弟進程等待） | **保留自研，不要換成 v3 內建** | 自研實作承擔了 3 個關鍵業務邏輯：(1) 互斥舊版 v1 `wincmp.exe`/`wincmp-wails.exe`；(2) 自我更新 `--restart` 重試等鎖 10 秒（`TryAcquireForRestart`）；(3) 等待舊檔名 `WinCMP_v2.1.9.exe`/`.old` 釋放 Job Object 與 Port（`WaitForSiblingWinCMPExit`）。僅需將喚回 callback 的 `runtime.WindowShow` 改為 `mainWin.Show()`。 |
| **`Updater`** | 自研 `internal/updater` | **保留自研，不要換成 v3 內建** | 已完整落實 `AGENTS.md` §5 安全規範（GitHub 白名單網域、強制 `checksums.txt` SHA-256 比對、Windows PE `MZ` 標頭驗證、舊檔名清理與回滾保護），可控性遠高於框架預設更新器。 |
| **`SystemTray`** | 第三方 `fyne.io/systray v1.12.1`（獨立 goroutine + `LockOSThread`） | **第一階段先保留，穩定後再評估遷至 v3 原生 `app.SystemTray`** | `tray.go` 僅有 2 個選單項目（顯示視窗、完全退出）與動態語系刷新。遷至原生 `app.SystemTray` 可移除 `fyne.io/systray`（及連帶的 `godbus/dbus` 等間接依賴）並減少多訊息迴圈風險，對未來 macOS 也更友善；但因 v3 Windows 托盤動態更新選單（`menuItem.SetLabel` + `menu.Update` 或重建 `SetMenu`）需實機驗證，建議拆出為獨立子任務，不與核心遷移綁在一起。 |

### 4.9 安全合規與專案文件同步（影響：低至中）

- **漏洞與依賴檢查**：切換 `github.com/wailsapp/wails/v3` 與安裝 `@wailsio/runtime` 後，必須通過 `govulncheck ./...` 與 `npm audit`，確認沒有引入已知漏洞或意外的 CGO 依賴。
- **第三方授權聲明**：依實際 `go.mod` 與 `frontend/package.json` 變更，同步檢視並更新 `THIRD-PARTY-NOTICES.md`（若後續移除 `fyne.io/systray` 亦一併清理）。
- **版本控制策略**：目前 `frontend/wailsjs/` 有納入 Git 追蹤；切換至 `frontend/bindings/` 後須決定是否納入版控，並確保 `task check-frontend`（`tsc --noEmit`）與 CI 步驟順序一致（若忽略版控，CI 與 `Taskfile` 在跑 `tsc` 前必須先執行 `wails3 generate bindings -ts`）。
- **文件與規範更新**：同步更新 `AGENTS.md`（Wails 版本、事件範例與 `Events.Off` 註記）、`docs/How to release new version.md`、`.agents/skills/wincmp-release/SKILL.md`、`readme.md`。

---

## 5. 分階段升級準備與執行路線圖

為將中斷風險降至最低，建議將升級拆為四個階段推進：

```text
[Phase 0: 2026-12 ~ 2027-01]    [Phase 1: 2027-01 ~ 02]    [Phase 2: 2027-02 ~ 03]    [Phase 3: 2027-03+]
  於現行 v2 完成無痛前置準備  --->  獨立分支 Spike 驗證  --->  正式遷移 v3 並全量回歸  --->  架構紅利與優化
  (可合併至 v2.1.x 日常發布)       (1-2 天技術探勘)           (建議釋出為 v2.2.0)         (原生 Tray / 拆 Service)
```

### Phase 0：前置解耦（立即可做，在 Wails v2 上零風險落地）

此階段所有改動完全相容 Wails v2，可拆分 PR 併入日常小版本發布：

1. **清除所有隱性 `window.go` / `window.runtime` 呼叫**（預估 0.5 天）：
   - 修正 `logStore.ts:132`、`DBExplorer.tsx:543-634`、`Dashboard.tsx:288-289`、`DependencyManager.tsx:267-268,340-341`、`TerminalLogs.tsx:198`，統一改走顯式 ESM import。
2. **獨立升級前端建置工具鏈**（預估 0.5–1 天）：
   - 將 `frontend/package.json` 的 `typescript` 升至 `5.x`、`vite` 升至 `5.x`/`6.x`、`@vitejs/plugin-react` 升至 `4.x`，修復可能的型別嚴格度差異，並驗證 `task build` 與 `node scripts/capture.js` 全數通過。
3. **解耦 `app.go` 開發期隔離判定**（預估 0.25 天）：
   - 讓 `app.go` 支援以環境變數（如 `WINCMP_DEV_DIR`）或 `go.mod` 判定 `build/dev`，不再單一依賴 `wails.json` 是否存在。
4. **（可選，已完成）先將 `bat/release.ps1` 遷移至 `scripts/release.js`**（預估 0.5 天）：
   - 已對齊 `AGENTS.md` §1 規範完成遷移並移除 `bat/release.ps1` 與 `release.bat`，統一由 `task release` / `node scripts/release.js` 執行，後續切換 `wails3` 編譯指令時不再維護雙套腳本。

### Phase 1：Wails v3 技術探勘 Spike（建議 2027-01 ~ 2027-02，1–2 天）

> 實測結果已記錄於 [wails_v3_phase1_spike_report.md](wails_v3_phase1_spike_report.md)（`spike/wails-v3` 分支，四項探勘驗證全數通過）。

開立獨立分支（例如 `spike/wails-v3`），只驗證 4 個不確定點，驗證完即記錄結論：

1. 本機安裝當時最新穩定版 `wails3` 並執行 `wails3 doctor`，確認 Windows 建置免 CGO、單一 `.exe` 大小、PerMonitorV2 高 DPI 表現與 Low IL -> Medium IL `icacls` 行為。
2. 實測 `wails3 generate bindings -ts` 對現有 71 支方法與 9 個 Model namespaces 的生成結果，確認有無不支援的 Go 型別或命名衝突。
3. 實測 `-tags server`（或 WebView2 CDP）是否能穩定支援 `scripts/capture.js` 全 16 張（2 主題 x 8 頁面）自動化截圖。
4. 實測 `govulncheck ./...` 對 `github.com/wailsapp/wails/v3` 依賴樹的掃描結果。

### Phase 2：正式遷移與回歸測試（建議 2027-02 ~ 2027-03，約 2–3 天）

> 程式、建置管線、CI、自動化截圖與文檔已於 `spike/wails-v3` 分支完成落地並通過全部自動化檢查；下節 §6.2 標記 `[ ]` 之項目待實機桌面啟動人工回歸確認。

目標於 **2027-03 底前發布正式版本**（保留至少 1 個月緩衝期應對使用者回饋，早於 2027-04-26 v2 Bug 修復截止日）：

1. **Go 端切換**：更新 `go.mod` 至鎖定版本之 `github.com/wailsapp/wails/v3`，改寫 `main.go`, `app.go`, `bridge.go`, `composer_bridge.go`, `downloader_bridge.go`, `tray.go`（首版暫保留 `fyne.io/systray`，僅替換 `Show`/`Quit` 呼叫與 `SingleInstance` 喚回函式）。
2. **前端切換**：安裝 `@wailsio/runtime`，以 `wails3 generate bindings -ts` 產生 `frontend/bindings/`，更新 14 支前端檔的 import 路徑、`Events.On` 的 `event.data` 解包、`Browser.OpenURL`、`Clipboard.SetText`，並移除舊 `frontend/wailsjs/`。
3. **建置與發布管線更新**：更新 `build/config.yml`、`build/windows/*`、`Taskfile.yml`、`.github/workflows/release.yml`、發布腳本與 Playwright 截圖腳本；同步更新 `AGENTS.md`、`docs/`、`wincmp-release` Skill。
4. **全量實機回歸驗證**（見第 6 節清單）。

### Phase 3：遷移後架構紅利（2027-03 之後，按需排程）

1. **原生化 SystemTray**：實測確認 Windows 動態切換語系（繁中 <-> 英文）於 `app.SystemTray` 穩定後，替換並移除 `fyne.io/systray` 依賴。
2. **拆分單體 `App` Service**：視維護需求，將 71 支 RPC 逐步拆為獨立 Service（如 `ConfigService`, `ServiceManager`, `ProjectService`, `DatabaseService`, `TerminalService`, `UpdaterService`）。
3. **跨平台開發**：在 Wails v3 底座上推進 macOS 支援（銜接 `docs/macos_porting_feasibility_and_roadmap.md`）。

---

## 6. 預估投入與遷移驗收清單（Checklist）

### 6.1 總工時預估

- **Phase 0（前置解耦）**：約 **1.0 – 1.75 人日**（不含遷移 `release.ps1` 約 1.0–1.25 人日）
- **Phase 1（Spike 驗證）**：約 **1.0 – 1.5 人日**
- **Phase 2（正式遷移與回歸）**：約 **2.0 – 3.0 人日**
- **合計（至正式上線）**：約 **4 – 6 人日**（不含 Phase 3 選配優化）

### 6.2 遷移交付驗收清單

**核心啟動與視窗生命週期**
- [ ] 冷啟動隱藏啟動 -> 前端主題載入完成呼叫 `ShowMainWindow()` 無白屏閃爍；5 秒安全兜底顯示有效。
- [ ] `BackgroundColour` Alpha 正確（不透明），高 DPI（125%/150%/200%）螢幕下視窗縮放清晰。
- [ ] 開啟「縮小至系統托盤」時，點右上角關閉會隱藏視窗且不退出；從托盤點擊「顯示 WinCMP」可正常喚回；點「完全退出」會觸發 `ServiceShutdown` 並完整清理所有子服務進程。
- [ ] 重複啟動 `WinCMP.exe` 時，`internal/singleinstance` 能正確喚回現有視窗並置頂聚焦。
- [ ] 自我更新與手動「重啟應用程式（`--restart`）」正常交棒，不發生單實例鎖衝突或舊子服務佔埠。

**前端事件與 RPC 整合**
- [ ] 全數 12 種自訂事件皆正確解包 `event.data`，且無殘留 `window.go` / `window.runtime` 存取。
- [ ] 所有事件監聽均保存並呼叫 `Events.On` 回傳的 `unsubscribe`，未使用全域 `Events.Off`。
- [ ] 即時系統日誌（`logStore`）、資源監控（每 2 秒 `resource_usage`）、服務恢復狀態（`services_status_changed`）、Hosts 失敗通知（`hosts_update_failed`）運作正常。
- [ ] ConPTY 專案終端（`terminal_output` / `terminal_exit`）與 Composer 面板（`composer_output` / `composer_exit`）串流無掉字與殘留監聽。
- [ ] 依賴庫下載進度條（`dependency_progress`）、複製連結（`Clipboard.SetText`）、開啟外部連結（`Browser.OpenURL`）、選擇資料夾對話框（`app.Dialog.OpenFile`）運作正常。
- [ ] DBExplorer 內的 MariaDB 與 Redis 瀏覽器皆可正常連線、查詢與瀏覽鍵值。

**建置、安全與發布管線**
- [x] `task check`（`tsc --noEmit` + `go vet ./...` + `go test -count=1 ./...` + `node --test scripts/release.test.js`）全部零錯誤。
- [x] `govulncheck ./...`（已同步升級 `filippo.io/edwards25519@v1.1.1`，symbol 與 package 皆 0 漏洞）與前端 `npm audit`（0 漏洞）通過。
- [x] `task run-build` 產出的 `build/bin/WinCMP.exe` 完整性等級為 Medium IL、版本號與 `VERSION` 一致、圖示與檔案屬性正確（無殘留 `.syso`）。
- [ ] 開發模式（`task run-dev`）資料仍隔離於 `build/dev/`，不污染專案根目錄（單元測試已覆蓋路徑解析，待實機啟動 `task run-dev` 確認熱重載體驗）。
- [x] 自動化截圖腳本（`node scripts/capture.js`）可完整產出雙主題 16 張截圖且實測 `build/dev/conf/wincmp.json` SHA-256 零變動。
- [ ] GitHub Actions `release.yml` 鎖定 `wails3@v3.1.0` 並成功產出 `.zip`、獨立 `.exe` 與 `checksums.txt`（YAML 與 `scripts/release.js` 已更新，待實際觸發 CI 驗證）。

---

## 參考資料

- Wails v3 官方遷移指南：<https://v3.wails.io/migration/v2-to-v3/>
- Wails v3 Server Builds（測試與 HTTP 模式）：<https://v3.wails.io/guides/server/>
- Wails v3 Binding System：<https://v3.wails.io/guides/bindings/>
- Wails 官方網站與月報（v3.0.0 發佈與 v2 維護期公告）：<https://wails.io/>
