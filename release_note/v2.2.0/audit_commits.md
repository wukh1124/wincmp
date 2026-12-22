# Release Audit Checklist: WinCMP v2.2.0

> **審核說明**：本檔案為發行前代碼變更之真實性、完整性核對底稿。

- **比對基準**：`v2.1.15..HEAD`
- **發行日期**：2026-12-22

## 1. 變更條目與代碼核對矩陣 (Audit Matrix)

### [Changed]
- [x] **桌面應用底層升級至 Wails v3**
  - **實際影響**：Go 後端由 `github.com/wailsapp/wails/v2` 遷移至 `github.com/wailsapp/wails/v3 v3.1.0`（`main.go`、`app.go`、`bridge.go`、`composer_bridge.go`、`downloader_bridge.go`、`tray.go`、`mode_desktop.go`、`mode_server.go`、`tray_server.go`）；前端由 `frontend/wailsjs/` 切換至 `@wailsio/runtime@3.1.0` 與 `frontend/bindings/`（1 Service / 71 Methods / 27 Models），全部 12 種事件監聽改為 `Events.On` 解包 `ev.data` 並維持 `unsubscribe`；實機桌面回歸與自動檢查均通過。
  - **關聯 Commit**：`7cf2b27` `chore(wails): complete Wails v3.1.0 phase 1 spike verification and report`、`1e857fc` `feat(wails): complete Wails v3.1.0 build, release, and capture migration`
  - **核心變更檔案**：`go.mod`、`main.go`、`app.go`、`bridge.go`、`composer_bridge.go`、`downloader_bridge.go`、`tray.go`、`frontend/package.json`、`frontend/vite.config.ts`、`frontend/bindings/**`、`frontend/src/**`
  - **查驗指令**：`git show 7cf2b27 --stat`、`git show 1e857fc --stat`

- [x] **精簡底層元件並優化高 DPI 顯示相容性**
  - **實際影響**：移除 `wails/v2` 相關間接相依（如 `labstack/echo`、`gorilla/websocket`、`leaanthony/*`）與舊 `wails.json`、`frontend/wailsjs/`；更新 `build/windows/info.json`（語系 `"0409"` 動態展開 `VERSION`）與 `build/windows/wails.exe.manifest`（`permonitorv2,permonitor`），由 `scripts/build-wails.js` 透過 `wails3 generate syso` 與 `CGO_ENABLED=0` 嵌入並於編譯後原子清理 `.syso`，維持單檔 `WinCMP.exe`（約 `20.71 MB`）與 Medium IL。
  - **關聯 Commit**：`1e857fc` `feat(wails): complete Wails v3.1.0 build, release, and capture migration`
  - **核心變更檔案**：`scripts/build-wails.js`、`build/windows/info.json`、`build/windows/wails.exe.manifest`、`Taskfile.yml`、`scripts/release.js`、`.github/workflows/release.yml`
  - **查驗指令**：`git show 1e857fc --stat`

### [Security]
- [x] **更新底層相依套件維持零已知漏洞**
  - **實際影響**：升級 `filippo.io/edwards25519` 至 `v1.1.1` 消除 `GO-2026-4503` package-level 提示，並同步完成 `wails/v3@v3.1.0` 與 `@wailsio/runtime@3.1.0` 升級；`govulncheck -show verbose ./...` 與 `frontend` `npm audit` 皆回報 0 漏洞。
  - **關聯 Commit**：`1e857fc` `feat(wails): complete Wails v3.1.0 build, release, and capture migration`
  - **核心變更檔案**：`go.mod`、`go.sum`、`frontend/package.json`、`frontend/package-lock.json`
  - **查驗指令**：`git show 1e857fc -- go.mod go.sum`

## 2. 未納入發布說明的 Commit 查驗
| Commit | 類型 | 標題 | 未納入原因 |
| :--- | :--- | :--- | :--- |
| `9f80b75` | docs | `docs(wails): add Wails v3 migration feasibility and impact assessment report` | 內部遷移評估文檔，不影響終端使用者 |
| `6cf5bcd` | chore | `chore(frontend): clean up global wails references and upgrade Vite 7 and TypeScript 5.9 for Wails v3 prep` | Wails v3 前置解耦與前端建置工具鏈升級，屬內部工程調整 |
| `cff395e` | chore | `chore(release): migrate bat/release.ps1 to Node.js scripts/release.js and remove legacy wrappers` | 內部發行打包腳本現代化，不影響終端使用者介面 |
| `55e1d65` | chore | `chore(frontend): sync Wails package.json.md5 after frontend toolchain upgrade` | Wails 建置快取校驗檔同步 |
| `5bc86af` | chore | `chore(wails): update task dev config for windows path` | 本機 `wails3 dev` 開發模式設定修正，不影響正式發行檔 |

## 3. 發布前動作確認清單
- [x] 1. 條目代碼核對通過
- [x] 2. `node .agents/skills/wincmp-release/scripts/validate_release.js` 通過
- [x] 3. `cd frontend && npm run build` 通過
- [x] 4. `go test -count=1 ./...` 與 `node --test scripts/release.test.js` 通過
- [ ] 5. 執行 `task capture`（`node scripts/capture.js`）產出帶有 `v2.2.0` 版本號的 16 張新版截圖
- [ ] 6. 執行 `task release`（`node scripts/release.js`）完成 `v2.2.0` 本地發行包與 `checksums.txt` 驗證
