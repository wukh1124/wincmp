# Release Audit Checklist: WinCMP v2.1.13

> **審核說明**：本檔案為發行前代碼變更之真實性、完整性核對底稿。

- **比對基準**：`v2.1.12..HEAD`
- **發行日期**：2026-12-12

## 1. 變更條目與代碼核對矩陣 (Audit Matrix)

### [Security]
- [x] **改用 Go 1.27.5 編譯**
  - **實際影響**：`go.mod` 的 `go` 指令由 `1.27.4` 提升為 `1.27.5`，`readme.md` 與 `readme_zh.md` 同步更新最低版本宣告為 `1.27.5+`。CI 的 `actions/setup-go` 透過 `go-version-file: 'go.mod'` 自動採用 Go 1.27.5 編譯，納入 2026-12-08 發布的 6 項標準庫安全修補（`CVE-2026-97053` `net/http` HTTPS 代理連線池外洩、`CVE-2026-97044` IDNA CPU 消耗、`CVE-2026-97050` `encoding/json` 記憶體/CPU 消耗、`CVE-2026-97047`/`97048`/`97049` `mime/multipart` 與 `httputil.ReverseProxy` DoS）。
  - **關聯 Commit**：`0f745dc` `build(go): require Go 1.27.5 for security fixes`
  - **核心變更檔案**：`go.mod`、`readme.md`、`readme_zh.md`
  - **查驗指令**：`git show 0f745dc --stat`

### [Dependencies]
- [x] **更新內建依賴目錄**
  - **實際影響**：更新 `conf/dependencies.json` 中 `cacert`（2026-12-03）、`composer`（2.11.4）、`heidisql`（12.23）、`mailpit`（1.35.0）、`node`（24.24.0，含安全更新）之版本、官方下載連結與 SHA-256 校驗碼，並同步更新 `docs/dependencies.md`。
  - **關聯 Commit**：`816021a` `chore(deps): update bundled dependencies catalog and sync docs`
  - **核心變更檔案**：`conf/dependencies.json`、`docs/dependencies.md`
  - **查驗指令**：`git show 816021a --stat`

## 2. 未納入發布說明的 Commit 查驗
| Commit | 類型 | 標題 | 未納入原因 |
| :--- | :--- | :--- | :--- |
| 無 | - | - | `v2.1.12..HEAD` 共 2 筆 Commit，皆已完整納入發布說明 |

## 3. 發布前動作確認清單
- [x] 1. 條目代碼核對通過
- [x] 2. `node .agents/skills/wincmp-release/scripts/validate_release.js` 通過
- [x] 3. `cd frontend && npm run build` 通過
- [x] 4. `go test ./...` 通過
- [ ] 5. 截圖確認（本版無 UI 變更，視需要決定是否重拍）
- [ ] 6. `.\release.bat` 成功生成 Release 壓縮包
