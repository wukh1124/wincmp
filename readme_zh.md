# WinCMP

![Go Version](https://img.shields.io/badge/Go-1.27.5+-00ADD8?style=for-the-badge&logo=go)
![Wails Version](https://img.shields.io/badge/Wails-v3.1.0-red?style=for-the-badge&logo=wails)
![React Version](https://img.shields.io/badge/React-v18-blue?style=for-the-badge&logo=react)
![Platform](https://img.shields.io/badge/Platform-Windows%2010%2F11-0078D6?style=for-the-badge&logo=windows)
![License](https://img.shields.io/badge/License-MIT-green.svg?style=for-the-badge)

**WinCMP** 是專為 Windows 設計的可攜式本地開發控制面板。
名稱來自 **Win**dows + **C**addy + **M**ariaDB + **P**HP。

受 XAMPP、Laragon 啟發，但更輕：免安裝、不污染系統 PATH，核心服務可在一般用戶權限下執行（Hosts 同步為選用，需 UAC）。以 Go + Wails v3 與 React 18 打造。

**下載：** [GitHub Releases](https://github.com/wukh1124/wincmp/releases/latest)

---

## 預覽

![WinCMP Dashboard](screenshot/sketch/dashboard.png)

---

## 特色

- **輕量單檔** — Go + Wails，使用系統 WebView2（非 Electron）。面板閒置記憶體約 150–250MB。
- **綠色可攜** — 遷移只需 `conf/wincmp.json` + `/bin`。
- **核心服務免 Admin** — Caddy、PHP-CGI、MariaDB、Mailpit、Redis 在用戶空間執行。*（Hosts 同步與部分依賴下載可能需 UAC。）*
- **現代化 UI** — 深色／淺色主題、即時服務狀態、專案互動終端。
- **PHP 多進程** — Caddy upstream 負載均衡；每版預設 3 個 FastCGI 進程（Dashboard 可調）。Port 規則 `3<主><次><序號>`。
- **框架 Preset** — 自動偵測 Laravel、Next.js、Nuxt、Astro、Vite、Django/FastAPI/Flask、PocketBase、Go API 等。
- **多 Runtime** — Node.js、Bun、Python、Go、Custom；Background / Terminal 雙模式。
- **內建終端** — ConPTY + xterm.js Drawer（PowerShell / CMD / Git Bash / WSL），支援 TAB 補齊。
- **依賴下載器** — 可下載 Caddy、PHP、MariaDB、Mailpit、Redis、Node.js、Bun、Composer、HeidiSQL 至 `/bin`。
- **資料庫工具** — 內建 DB Explorer，可一鍵以 HeidiSQL 開啟。
- **環境隔離** — 只對子進程注入 `PATH`，不改系統全域設定。
- **熱重載** — 專案設定寫入 `conf/sites/` 後 reload Caddy，面板本身不必重啟。

---

## 目錄結構

```text
wincmp/
├── main.go / app.go / bridge.go
├── downloader_bridge.go
├── conf/
│   ├── wincmp.json          # 主設定（專案 + 全域）
│   ├── Caddyfile
│   ├── my.ini
│   ├── dependencies.json    # 下載器版本目錄
│   ├── snippets/  sites/  ssl/
├── bin/                     # 服務執行檔（自備或下載）
│   ├── caddy/  mariadb/  php/
│   ├── mailpit/  redis/
│   ├── node/  bun/  composer/  heidisql/
├── data/mariadb/
├── logs/
├── www/
├── internal/                # config、scanner、process、detect、preset、hosts …
└── frontend/                # React + TypeScript
```

應用實際讀寫的設定路徑：**`conf/wincmp.json`**。

---

## 架構重點

**PHP Port** — `3<主版本><次版本><序號>`：
PHP 7.3 → `37300+`；PHP 8.2 → `38200+`；PHP 8.5 → `38500+`。每版預設 3 個進程，可調整。

**設定生效** — UI 更新 `conf/wincmp.json` → 重寫 `conf/sites/{project}.caddy` → `caddy reload`。

**PATH 隔離** — 僅在子進程環境前置二進位目錄，不改寫系統 PATH。

---

## 開發

### 環境需求

- Go 1.27.5+（`go.mod` 宣告的最低版本；更舊版本含未修補的標準庫 CVE）
- [Wails v3.1.0](https://v3.wails.io/)（`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`，用 `task doctor` 檢查；Windows 建置免 CGO/MinGW）
- Node.js 22+

### 指令

#### 0. 任務捷徑（Taskfile）

安裝 [go-task](https://taskfile.dev/) 後可使用統一入口（建置任務會同時校正 exe 完整性等級）：

```bash
go install github.com/go-task/task/v3/cmd/task@latest
task --list      # 列出所有任務
task doctor      # 檢查 Go / Wails / WebView2 版本
task run-build   # 正式建置：bindings + 前端 + .syso + Go（CGO_ENABLED=0），讀取 VERSION
task build-frontend  # 只建前端：tsc + vite build -> frontend/dist
task build-backend   # 只建 Go：沿用現有 frontend/dist
task build-server    # 建置 Wails v3 headless server 模式（供自動化截圖）
task run-dev     # 開發模式（wails3 dev）
task capture     # 自動化截圖（16 張雙主題截圖）
task check       # 前端型別 + Go 檢查與測試 + 發行腳本測試
task test        # 只跑 Go 單元測試（go test ./...）
task clean       # 清理產物
task run-zip     # 打包純源碼 7z
task release     # 自動化發行打包（編譯並產出 zip、獨立 exe 與 checksums）
```

#### 1. 建置與執行

```bash
# 啟動本機開發熱重載
task run-dev
# 或直接執行：
wails3 dev -config build/config.yml

# 建置發行檔（動態讀取 VERSION、嵌入圖示/manifest/版本屬性、CGO_ENABLED=0）
go mod tidy
cd frontend && npm install && cd ..
task run-build
# 或直接以 Node.js 執行：
node scripts/build-wails.js

# 自動化發布打包（於 ../wincmp-release-only/ 產生 zip、獨立 exe 與 checksums.txt）
task release
# 或直接以 Node.js 執行：
node scripts/release.js
```

#### 2. 自動化截圖 (Playwright)

```bash
# 執行截圖並自動備份上一版舊圖（自動以 Wails v3 server 唯讀模式啟動，不需另開終端）
task capture
# 或直接執行：
node scripts/capture.js

# 截圖並直接同步至官網目錄
node scripts/capture.js --sync-website
```

#### 3. 官網本地預覽與資源同步

```bash
# 一鍵同步 icon、截圖並產出 website/release.json 供本地官網測試
node scripts/sync-website.js

# 或僅重新產生 website/release.json（CI 部署自動執行）
node scripts/generate-release-json.js
```

終端用戶安裝說明見 [`packaging/wincmp/readme_zh.md`](packaging/wincmp/readme_zh.md)。

---

## Roadmap

### 已完成

- Wails + React UI、多分頁日誌、系統匣、還原上次服務
- MariaDB 掃描、DB Explorer + HeidiSQL、Hosts 同步與備份
- PHP 多進程、Runtime 多環境、框架 Preset
- 專案終端（ConPTY + xterm.js）、Mailpit、Redis + PHP Redis 擴充
- 依賴下載器（Caddy/PHP/MariaDB/Node/Bun/Composer/HeidiSQL/Mailpit/Redis）
- PHP OPcache 自動優化、專案拖曳排序

### 計畫中

- PHP 進程 Watchdog／自動恢復

---

## Credits

- [Go](https://go.dev/)、[Wails v3](https://v3.wails.io/)、[React 18](https://react.dev/)
- [Windows ConPTY](https://learn.microsoft.com/windows/console/pseudoconsole)、[xterm.js](https://xtermjs.org/)
- 管理的服務：Caddy、MariaDB、PHP、Mailpit、Redis
- 主題靈感：[Open Design](https://github.com/nexu-io/open-design)

## 授權與商標聲明

- **主程式授權**：[MIT License](LICENSE)
- **第三方組件與授權宣告**：詳見 [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md)。
- **商標免責聲明**：WinCMP 為獨立開源工具。文中提及之 Caddy、MariaDB、Redis、PHP、Node.js、Composer、HeidiSQL、Mailpit 等產品名稱與商標均屬其各自權利人所有，無直接附屬、贊助或背書關係。

