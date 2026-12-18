# Release Audit Checklist: WinCMP v2.1.14

> **審核說明**：本檔案為發行前代碼變更之真實性、完整性核對底稿。

- **比對基準**：`v2.1.13..HEAD`
- **發行日期**：2026-12-18

## 1. 變更條目與代碼核對矩陣 (Audit Matrix)

### [Added]
- [x] **頂部欄依賴庫快速入口**
  - **實際影響**：抽出 `frontend/src/dependencyUpdates.ts` 共用版本比對工具（僅針對本機已安裝項目比對遠端目錄），於 `App.tsx` 頂部欄新增全域依賴庫快速入口與 `DependencyManager` 彈窗；有可更新項目時切換為「依賴可更新」並提供 Hover 清單預覽；`DependencyManager.tsx` 與 `Dashboard.tsx` 透過 `wincmp_deps_updated` 同步刷新狀態。
  - **關聯 Commit**：`dc0fdd9` `feat(ui): streamline topbar dependency access and remove onboarding guides`
  - **核心變更檔案**：`frontend/src/dependencyUpdates.ts`、`frontend/src/App.tsx`、`frontend/src/components/DependencyManager.tsx`、`frontend/src/i18n.ts`
  - **查驗指令**：`git show dc0fdd9 --stat`

- [x] **CA 憑證包自動驗證與更新**
  - **實際影響**：`internal/process/php.go` 新增 `ensureCacert()`，啟動 PHP-CGI 時校驗 `conf/ssl/cacert.pem` 與 `conf/dependencies.json` 的 SHA-256，不一致時安全下載並驗證雜湊後覆蓋，失敗保留原檔並於 `php_cacert_test.go` 覆蓋單元測試。
  - **關聯 Commit**：`f567b90` `feat(process): auto-update cacert.pem on sha256 mismatch with verification`
  - **核心變更檔案**：`internal/process/php.go`、`internal/process/php_cacert_test.go`、`internal/i18n/i18n.go`、`frontend/src/i18n.ts`
  - **查驗指令**：`git show f567b90 --stat`

### [Changed]
- [x] **版本更新體驗與頁面改版**
  - **實際影響**：`App.tsx` 啟動讀取 `GetConfig()` 時立即套用後端已校驗的 `has_update_available` 與 `latest_update_version` 快取；`app.go` 的 `startUpdateCheckTimer()` 改由 `shouldCheckUpdate()` 控制，避免未滿間隔時重複請求遠端。`VersionUpdate.tsx` 重構為與 `Settings.tsx` 一致的頁首與單卡滿版佈局，移除 SmartScreen 提醒與冗餘狀態卡，整合「立即更新並重啟」於頁首與「在 GitHub 查看」於卡片標題列右側。
  - **關聯 Commit**：`62d7d23` `feat(updater): respect check interval on startup and redesign version update page`、`dc0fdd9` `feat(ui): streamline topbar dependency access and remove onboarding guides`
  - **核心變更檔案**：`app.go`、`frontend/src/components/VersionUpdate.tsx`、`frontend/src/App.tsx`、`frontend/src/i18n.ts`
  - **查驗指令**：`git show 62d7d23 --stat`

- [x] **全系統原生字型與頂部欄微調**
  - **實際影響**：移除 `frontend/index.html` 的 Google Fonts 外連，於 `frontend/src/themes.css` 的 `:root` 統一 Windows 原生現代字型棧（`Segoe UI Variable` / `Segoe UI` / `Microsoft JhengHei UI` + `Cascadia Mono` / `Consolas`），並移除 Sketch 主題舊字型補償。頂部欄統一無灰底淡化互動與 `em` 圖示縮放，版本號固定顯示 `CloudDownload` 圖示、反色自訂懸浮氣泡與有更新時的「(有新版本)」後綴。
  - **關聯 Commit**：`7c7df5f` `style(ui): unify native Windows font stack and remove guide styles`、`dc0fdd9` `feat(ui): streamline topbar dependency access and remove onboarding guides`
  - **核心變更檔案**：`frontend/index.html`、`frontend/src/themes.css`、`frontend/src/App.tsx`
  - **查驗指令**：`git show 7c7df5f --stat`

### [Removed]
- [x] **精簡重複按鈕與引導氣泡**
  - **實際影響**：移除 `Dashboard.tsx` 與 `Settings.tsx` 頁首重複的「依賴庫管理」按鈕；全面移除側邊欄、依賴庫與專案管理的新手引導氣泡元件與 `style.css` / `themes.css` 中對應樣式與 CSS 變數。
  - **關聯 Commit**：`dc0fdd9` `feat(ui): streamline topbar dependency access and remove onboarding guides`、`7c7df5f` `style(ui): unify native Windows font stack and remove guide styles`
  - **核心變更檔案**：`frontend/src/components/Dashboard.tsx`、`frontend/src/components/Settings.tsx`、`frontend/src/components/Projects.tsx`、`frontend/src/App.tsx`、`frontend/src/style.css`、`frontend/src/themes.css`
  - **查驗指令**：`git show dc0fdd9 --stat`

### [Dependencies]
- [x] **更新 PHP 8.2–8.6 安全修補版本**
  - **實際影響**：更新 `conf/dependencies.json` 中 `php82` (8.2.37)、`php83` (8.3.38)、`php84` (8.4.29)、`php85` (8.5.14)、`php86` (8.6.1) 的官方下載連結與 SHA-256，並同步更新 `docs/dependencies.md`。
  - **關聯 Commit**：`de9fb03` `chore(deps): update php 8.2-8.6 security releases and sync docs`
  - **核心變更檔案**：`conf/dependencies.json`、`docs/dependencies.md`
  - **查驗指令**：`git show de9fb03 --stat`

## 2. 未納入發布說明的 Commit 查驗
| Commit | 類型 | 標題 | 未納入原因 |
| :--- | :--- | :--- | :--- |
| `12adcb0` | `docs` | `docs(plan): update v2.1.14 development plan` | 內部開發規劃筆記（`docs/plan/`），非使用者面向功能變更 |
| `cfc3f35` | `feat` | `feat(website): migrate docs page to clean /docs/ route and remove stale version fallback` | 官網文檔路由美化（`/docs/` 並保留舊 `docs.html` 跳轉）與本機預覽 fallback 清理，非桌面端核心功能異動 |

## 3. 發布前動作確認清單
- [x] 1. 條目代碼核對通過
- [x] 2. `node .agents/skills/wincmp-release/scripts/validate_release.js` 通過
- [x] 3. `cd frontend && npm run build` 通過
- [x] 4. `go test ./...` 通過
- [x] 5. 本機啟動 `wails dev` 並執行 `node scripts/capture.js`（已更新 16 張截圖並同步本機官網預覽）
- [ ] 6. `.\release.bat` 成功生成 Release 壓縮包
