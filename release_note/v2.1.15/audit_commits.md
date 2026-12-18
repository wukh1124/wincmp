# Release Audit Checklist: WinCMP v2.1.15

> **審核說明**：本檔案為發行前代碼變更之真實性、完整性核對底稿。

- **比對基準**：`v2.1.14..HEAD`
- **發行日期**：2026-12-18

## 1. 變更條目與代碼核對矩陣 (Audit Matrix)

### [Added]
- [x] **依賴更新自動重啟與無縫切換**
  - **實際影響**：`downloader_bridge.go` 於 `runDependencyDownloadPipeline` 下載與 SHA-256 校驗完成後，針對常駐核心服務（MariaDB、Caddy、Mailpit、Redis、PHP）自動記錄原運行狀態、優雅停止舊版並等待退出，安裝掃描完成後若原為運行中則自動啟動新版並推送狀態事件。
  - **關聯 Commit**：`14e50d0` `feat(deps): auto-restart updated services, heal lingering processes, and generalize stale version cleanup`
  - **核心變更檔案**：`downloader_bridge.go`、`internal/i18n/i18n.go`、`app_test.go`
  - **查驗指令**：`git show 14e50d0 --stat`

- [x] **全依賴舊版本清理提醒**
  - **實際影響**：`internal/scanner/scanner.go` 新增通用分組偵測 `detectStaleVersions` 與 `ScanResult.SkippedVersions`（PHP/MariaDB 依 `Major.Minor`、其餘依 `Major` 分組並保留 `SkippedPHP` 向後相容）；`downloader_bridge.go` 新增白名單與路徑邊界校驗之 `RemoveStaleDependencyVersion(depKey, version)` 並保護使用中的互動工具（HeidiSQL、Node.js）；`DependencyManager.tsx` 將舊版清理提示列推廣至全部核心依賴卡片。
  - **關聯 Commit**：`14e50d0` `feat(deps): auto-restart updated services, heal lingering processes, and generalize stale version cleanup`
  - **核心變更檔案**：`internal/scanner/scanner.go`、`internal/scanner/scanner_test.go`、`downloader_bridge.go`、`frontend/src/components/DependencyManager.tsx`、`frontend/src/i18n.ts`、`internal/i18n/i18n.go`
  - **查驗指令**：`git show 14e50d0 --stat`

- [x] **版本更新頁瀏覽近期發行說明**
  - **實際影響**：`internal/updater/updater.go` 改為單次請求取得近期穩定版清單（最多 5 版）並新增按需快取載入之 `FetchReleaseNotesByTag(tag)`；`bridge.go` 暴露 `GetReleaseNotesByTag`；`updateStore.ts` 與 `VersionUpdate.tsx` 新增版本下拉選單切換瀏覽歷史雙語更新說明與對應 GitHub 連結。
  - **關聯 Commit**：`70a1000` `feat(ui): unify header spacing, add recent release notes selector, and strip duplicate release title`
  - **核心變更檔案**：`internal/updater/updater.go`、`internal/updater/updater_test.go`、`bridge.go`、`frontend/src/components/updateStore.ts`、`frontend/src/components/VersionUpdate.tsx`、`frontend/src/i18n.ts`
  - **查驗指令**：`git show 70a1000 --stat`

### [Changed]
- [x] **各頁面標頭間距統一與發行說明排版優化**
  - **實際影響**：統一 `ResourceMonitor.tsx`、`Settings.tsx` 與 `VersionUpdate.tsx` 的標頭與下方內容區間距；`.github/workflows/release.yml` 讀取英文 Release Note 作為 GitHub Release 內文時自動剝離首行重複的 `# WinCMP v...` 標題行。
  - **關聯 Commit**：`70a1000` `feat(ui): unify header spacing, add recent release notes selector, and strip duplicate release title`
  - **核心變更檔案**：`frontend/src/components/ResourceMonitor.tsx`、`frontend/src/components/Settings.tsx`、`frontend/src/components/VersionUpdate.tsx`、`.github/workflows/release.yml`
  - **查驗指令**：`git show 70a1000 --stat`

### [Fixed]
- [x] **修復升級服務後舊版進程殘留導致啟動失敗**
  - **實際影響**：`internal/process/mariadb.go` 強化 `StopMariaDB` 在 `mariadb-admin shutdown` 後等待進程完全退出（超時 fallback 強制清理），並於啟動 MariaDB 前偵測與優雅關閉其他版本或 `bin/mariadb` 下殘留的 `mariadbd.exe`；`manager.go` 新增 `GetRunningKeysByPrefix`；`caddy.go`、`mailpit.go`、`redis.go`、`php.go` 同步補齊啟動前殘留孤兒進程偵測與清理。
  - **關聯 Commit**：`14e50d0` `feat(deps): auto-restart updated services, heal lingering processes, and generalize stale version cleanup`
  - **核心變更檔案**：`internal/process/mariadb.go`、`internal/process/manager.go`、`internal/process/caddy.go`、`internal/process/mailpit.go`、`internal/process/redis.go`、`internal/process/php.go`
  - **查驗指令**：`git show 14e50d0 --stat`

## 2. 未納入發布說明的 Commit 查驗
| Commit | 類型 | 標題 | 未納入原因 |
| :--- | :--- | :--- | :--- |
| （無） | - | 本次 `v2.1.14..HEAD` 所有提交皆已對應納入發布說明 | - |

## 3. 發布前動作確認清單
- [x] 1. 條目代碼核對通過
- [x] 2. `node .agents/skills/wincmp-release/scripts/validate_release.js` 通過
- [x] 3. `cd frontend && npm run build` 通過
- [x] 4. `go test ./...` 通過
- [ ] 5. 本機啟動 `wails dev` 並執行 `node scripts/capture.js`
- [ ] 6. `.\release.bat` 成功生成 Release 壓縮包
