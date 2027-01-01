# Release Audit Checklist: WinCMP v2.2.1

> **審核說明**：本檔案為發行前代碼變更之真實性、完整性核對底稿。

- **比對基準**：`v2.2.0..HEAD`
- **發行日期**：2027-01-02

## 1. 變更條目與代碼核對矩陣 (Audit Matrix)

### [Added]
- [x] **PHP CLI 環境與 IDE / 終端機一鍵整合**
  - **實際影響**：新增 `internal/cli` 套件（`shim.go`、`integrations.go`、`jsonc.go`、`wt_settings.go`、`cmd_shortcut.go`、`cli_test.go`）與 `cli_bridge.go`、`cli_bridge_test.go`，於 `bin/cli/` 管理 PHP 與 Composer shim、版本分支別名與自訂別名，支援一鍵整合 Antigravity / VS Code / VS Code Insiders / Cursor / Windsurf / 自訂 IDE `settings.json`（保留 JSONC 註解並先建立 `.wincmp.bak` 備份）、PowerShell 5.1 / PowerShell 7+、Windows Terminal & 開始選單 CMD 捷徑、Git Bash `~/.bashrc` 與使用者級 `HKCU\Environment\Path`，內含檔案鎖定防護、自訂 IDE JSON/JSONC 驗證及背景自動同步監聽（`cli_status_changed`）。
  - **關聯 Commit**：`e30ecc1` `feat(cli): add managed bin/cli PHP & Composer shims with IDE and terminal integration`、`f5c9b6a` `feat(cli): add one-click Windows Terminal CMD integration`、`5339803` `feat(cli): redesign CLI integration modal with opaque themes, categories, and auto-sync watcher`、`60e26aa` `feat(cli): polish PHP CLI manager UI, add disable tooltip, and harden file locking & custom IDE validation`
  - **核心變更檔案**：`app.go`、`bridge.go`、`cli_bridge.go`、`cli_bridge_test.go`、`downloader_bridge.go`、`internal/cli/**`、`internal/config/config.go`、`internal/config/init.go`、`internal/i18n/i18n.go`、`frontend/bindings/**`、`frontend/src/components/CLIManagerModal.tsx`、`frontend/src/i18n.ts`
  - **查驗指令**：`git show e30ecc1 --stat`、`git show f5c9b6a --stat`、`git show 5339803 --stat`、`git show 60e26aa --stat`

- [x] **儀表板快速切換預設 PHP CLI**
  - **實際影響**：於 `Dashboard.tsx` PHP 版本卡片與 `Settings.tsx` 整合目前預設 PHP CLI 狀態顯示、一鍵設為 CLI / 停用 CLI 按鈕與開啟 CLI 管理彈窗入口，並透過 `wincmp_cli_updated` 與 `cli_status_changed` 保持多處狀態即時一致。
  - **關聯 Commit**：`e30ecc1`、`5339803`、`60e26aa`
  - **核心變更檔案**：`frontend/src/components/Dashboard.tsx`、`frontend/src/components/Settings.tsx`、`frontend/src/components/CLIManagerModal.tsx`
  - **查驗指令**：`git diff v2.2.0..HEAD -- frontend/src/components/Dashboard.tsx frontend/src/components/Settings.tsx`

### [Changed]
- [x] **優化多主題彈窗視覺與頁面排版**
  - **實際影響**：於 `themes.css` 與 `style.css` 導入不透明彈窗背景（`--modal-bg`、`--border-strong`、`--modal-shadow`）並套用至 `App.tsx`、`CLIManagerModal.tsx`、`ComposerModal.tsx`、`DependencyManager.tsx`、`ProjectTerminal.tsx`、`Projects.tsx`；重新設計 `CLIManagerModal.tsx`（分頁與分類篩選、長路徑縮略、終端指令折疊小抄、停用按鈕 Tooltip）與 `Settings.tsx` 卡片佈局。
  - **關聯 Commit**：`5339803`、`60e26aa`
  - **核心變更檔案**：`frontend/src/themes.css`、`frontend/src/style.css`、`frontend/src/App.tsx`、`frontend/src/components/CLIManagerModal.tsx`、`frontend/src/components/Settings.tsx`、`frontend/src/components/ComposerModal.tsx`、`frontend/src/components/DependencyManager.tsx`、`frontend/src/components/ProjectTerminal.tsx`、`frontend/src/components/Projects.tsx`
  - **查驗指令**：`git show 5339803 --stat`、`git show 60e26aa --stat`

### [Fixed]
- [x] **修正 PHP 8.5 等內建 OPcache 版本的啟動警告**
  - **實際影響**：於 `internal/config/init.go` 新增 `parseActivePHPZendExtensionName` 檢查，若 `ext/php_opcache.dll` 不存在（例如 PHP 8.5+ 已內建 OPcache），動態產生的有效 `php.ini` 會自動註解掉 `zend_extension=opcache`，並補齊單元測試。
  - **關聯 Commit**：`b3bd204` `fix(config): omit zend_extension=opcache when php_opcache.dll is built-in`
  - **核心變更檔案**：`internal/config/init.go`、`internal/config/init_test.go`
  - **查驗指令**：`git show b3bd204 --stat`

- [x] **修正 Windows 埠口衝突偵測與 Python 日誌亂碼**
  - **實際影響**：於 `internal/port/port.go` 同時探測 IPv4/IPv6 wildcard 與 loopback 並識別 `WSAEADDRINUSE` / `WSAEACCES`（系統排除埠與權限拒絕）；於 `internal/process/runtime.go` 對 Python Runtime 自動注入 `PYTHONUTF8=1` 與 `PYTHONIOENCODING=utf-8`，並補齊單元測試。
  - **關聯 Commit**：`a5a170c` `fix(runtime): handle Windows WSAEACCES/WSAEADDRINUSE in port check and force Python UTF-8 output`
  - **核心變更檔案**：`internal/port/port.go`、`internal/port/port_test.go`、`internal/process/runtime.go`、`internal/process/runtime_test.go`
  - **查驗指令**：`git show a5a170c --stat`

### [Dependencies]
- [x] **更新內建依賴元件版本**
  - **實際影響**：更新 `conf/dependencies.json` 與 `docs/dependencies.md`，將 Mailpit 由 `1.35.0` 升至 `1.35.1`，`php_redis`（PHP 8.2 / 8.3 / 8.4 / 8.5）由 `6.3.0` 升至 `6.4.0` 並更新 SHA-256 校驗值。
  - **關聯 Commit**：`ccc99f4` `chore(deps): update mailpit to 1.35.1 and php_redis to 6.4.0`
  - **核心變更檔案**：`conf/dependencies.json`、`docs/dependencies.md`
  - **查驗指令**：`git show ccc99f4 --stat`

## 2. 未納入發布說明的 Commit 查驗
| Commit | 類型 | 標題 | 未納入原因 |
| :--- | :--- | :--- | :--- |
| *(無)* | — | 本次 `v2.2.0..HEAD` 全部 7 筆 commit 皆已納入對應發布說明分類 | — |

## 3. 發布前動作確認清單
- [x] 1. 條目代碼核對通過
- [x] 2. `node .agents/skills/wincmp-release/scripts/validate_release.js` 通過
- [x] 3. `cd frontend && npm run build` 通過
- [x] 4. `go test -count=1 ./...` 與 `node --test scripts/release.test.js` 通過
- [x] 5. `node scripts/capture.js` 完成（16 張雙主題截圖全數通過，MariaDB / WebView2 狀態皆正確且無改寫本機設定檔）
- [x] 6. `node scripts/release.js` 成功生成 `wincmp-v2.2.1-win-x64.zip`、`WinCMP_v2.2.1.exe` 與 `checksums.txt`
