# Release Audit Checklist: WinCMP v2.1.12

> **審核說明**：本檔案為發行前代碼變更之真實性、完整性核對底稿。

- **比對基準**：`v2.1.11..HEAD`
- **發行日期**：2026-12-02

## 1. 變更條目與代碼核對矩陣 (Audit Matrix)

### [Added]
- [x] **Laravel WebSocket 複合專案類型**
  - **實際影響**：新增 `laravel_websocket` Preset（預設 Port `6001`、`RuntimePHP` / `PHP CLI`、`php artisan websockets:serve --port=%PORT%`），支援混合 Caddyfile（`/app/*`、`/apps/*` 代理至 WebSocket Port，其餘導向 Laravel `public/` 與 PHP-CGI）及內建 PHP + `PHPRC` 注入。
  - **關聯 Commit**：`07951ba` `feat(preset): add laravel_websocket preset and PHP CLI runtime support`、`c3843bd` `feat(preset): upgrade laravel_websocket to hybrid PHP-CGI + WebSocket proxy with PHPRC`
  - **核心變更檔案**：`internal/preset/preset.go`, `internal/process/runtime.go`, `internal/config/config.go`, `bridge.go`, `frontend/src/components/Projects.tsx`, `frontend/src/i18n.ts`, `internal/i18n/i18n.go`
  - **查驗指令**：`git show 07951ba --stat && git show c3843bd --stat`

- [x] **Laravel Vite (React/Vue) 複合專案類型**
  - **實際影響**：新增 `laravel_vite` Preset（預設 Port `5173`、支援 Node.js / Bun / Auto / Custom），Caddyfile 代理 Vite HMR 與前端資源路徑並將其餘請求交由 Laravel PHP FastCGI 處理，允許設定 `php_version` 且根目錄自動解析至 `public/`。
  - **關聯 Commit**：`d3441cb` `feat(preset): add composite laravel_vite project type with caddy hmr proxy`
  - **核心變更檔案**：`internal/preset/preset.go`, `internal/config/config.go`, `internal/process/runtime.go`, `bridge.go`, `frontend/src/components/Projects.tsx`, `frontend/src/i18n.ts`
  - **查驗指令**：`git show d3441cb --stat`

- [x] **使用文檔快捷入口**
  - **實際影響**：新增 `frontend/src/links.ts` 集中管理外部連結，於 Topbar 加入「使用文檔」按鈕及於 Projects 空白狀態加入「快速上手指南」按鈕。
  - **關聯 Commit**：`f61ca76` `feat(ui): add documentation links in topbar and projects empty state`
  - **核心變更檔案**：`frontend/src/links.ts`, `frontend/src/App.tsx`, `frontend/src/components/Projects.tsx`, `frontend/src/components/VersionUpdate.tsx`, `frontend/src/i18n.ts`
  - **查驗指令**：`git show f61ca76 --stat`

### [Changed]
- [x] **版本更新頁面改版與進度保留 & 資源監控切頁秒開**
  - **實際影響**：後端更新檢查改為並行抓取 `checksums.txt` 與雙語 Release Notes 並加入強制檢查冷卻；後端資源監控合併重複計算為單一快照；前端新增 `updateStore.ts` 與 `resourceStore.ts` 保留跨頁狀態與進度，重構 `VersionUpdate.tsx` 卡片版面並移除 `ResourceMonitor.tsx` 殘留 Emoji 與非手動動畫。
  - **關聯 Commit**：`db44c7a` `feat(ui): optimize version update UX and resource monitor snapshot caching`
  - **核心變更檔案**：`internal/updater/updater.go`, `internal/resource/monitor.go`, `bridge.go`, `frontend/src/components/updateStore.ts`, `frontend/src/components/resourceStore.ts`, `frontend/src/components/VersionUpdate.tsx`, `frontend/src/components/ResourceMonitor.tsx`, `frontend/src/i18n.ts`
  - **查驗指令**：`git show db44c7a --stat`

- [x] **網域別名按鈕樣式調整**
  - **實際影響**：調整專案編輯視窗中網域別名的「移除」與「新增別名網域」按鈕樣式。
  - **關聯 Commit**：`c0c7953` `style(projects): refine domain alias remove and add buttons`
  - **核心變更檔案**：`frontend/src/components/Projects.tsx`, `frontend/src/style.css`
  - **查驗指令**：`git show c0c7953 --stat`

## 2. 未納入發布說明的 Commit 查驗
| Commit | 類型 | 標題 | 未納入原因 |
| :--- | :--- | :--- | :--- |
| （無） | — | — | 本次 `v2.1.11..HEAD` 全數 6 筆 Commit 皆已納入對應條目 |

## 3. 發布前動作確認清單
- [x] 1. 條目代碼核對通過
- [x] 2. `node .agents/skills/wincmp-release/scripts/validate_release.js` 通過
- [x] 3. `cd frontend && npm run build` 通過
- [x] 4. `go test ./...` 通過
- [ ] 5. `wails dev` 已啟動且 `node scripts/capture.js` 完成
- [ ] 6. `.\release.bat` 成功生成 Release 壓縮包
