# WinCMP 新版本發布指南

Feature 開發完成後，走這份流程發版。  
**對外說明唯一來源**：`release_note/vX.Y.Z/release_notes.md` + `release_notes_zh.md`  
（根目錄不寫 CHANGELOG；歷史在 `release_note/archives/`）

---

## 0. 什麼時候啟動

- 功能已合入目標分支（建議 `main`）
- `go test ./...`、`cd frontend && npm run build` 無錯誤
- 依賴若有變動，已確認 `conf/dependencies.json` 可用

對 Agent 說：

```text
使用 wincmp-release skill，準備發布 vX.Y.Z。
```

Agent 會做：對照上一 tag 寫 release notes / audit、更新 `VERSION`、跑 pre-flight、協助截圖與打包。  
**Agent 不會自動 `git push` / `git tag`**，推送與打 tag 由你確認後執行。

---

## 1. Agent 任務清單（給 Agent 執行）

1. **變更分析**  
   `git tag -l --sort=-v:refname`  
   `git log <last_tag>..HEAD --oneline`  
   `git diff --name-only <last_tag>..HEAD -- frontend/ internal/ app.go bridge.go conf/`

2. **寫 Release Notes**（建立 `release_note/vX.Y.Z/`）  
   - `release_notes.md`（英文）  
   - `release_notes_zh.md`（繁中）  
   - `audit_commits.md`（內部對照 commit / 檔案）

3. **更新 `VERSION`** 為 `x.y.z`（不加 `v`）
4. **在雙語 notes 寫入發布日期行**（必填；不再使用 `release_info.json`）
   - 英文：`Release date: YYYY-MM-DD`
   - 繁中：`發布日期：YYYY-MM-DD`
   - 位置：主標題 `# WinCMP vX.Y.Z` 之後單獨一行
   - 官網 `generate-release-json.js` 以 VERSION 定版號、以 notes 日期行定 `release_date`（缺日期時 fallback git tag）

5. **驗證**
   ```powershell
   node .agents/skills/wincmp-release/scripts/validate_release.js
   go run scripts/check_deps.go --check
   ```

6. **截圖**（內建自動啟動 Wails v3 `-tags server` 唯讀模式，不改寫 `conf/wincmp.json`）
   ```powershell
   task capture
   # 或直接執行（可加 --sync-website 同步至官網目錄）
   node scripts/capture.js
   ```
   腳本以 **git tag** 找上一版，把舊圖備份到 `screenshot/backup/v{發布前舊版}/`，再產出 dark/sketch 各 8 張。

7. **打包**（本地驗證產物；正式 build 以 CI 為準）
   ```powershell
   task release
   # 或直接執行
   node scripts/release.js
   ```
   確認 notes **不是** stub，且含發布日期行。

8. **輸出審核清單給你**（見下一節），等你確認後由你 commit / push / tag。

---

## 2. 人工審核（必做）

### 2.1 Release Notes
- [ ] 中英文內容對齊，功能點有寫到、沒寫錯
- [ ] 分類只用：`Added` / `Changed` / `Deprecated` / `Removed` / `Fixed` / `Security` / `Dependencies`
- [ ] 沒有 commit hash、PR 編號
- [ ] `Getting Started` 的 zip / exe 檔名與版號一致

### 2.2 Git Commit 內容
- [ ] `git status` / `git diff --cached` 只含該 release 應提交的檔
- [ ] 建議 staged：`VERSION`、`release_note/vX.Y.Z/`、`screenshot/`、`conf/dependencies.json`（若依賴有改）、本次功能原始碼
- [ ] 不要提交：`*.exe` / `*.zip`、`wincmp-release-only/`、`screenshot/backup/`
- [ ] commit message 使用 `type(scope): description`

### 2.3 截圖
- [ ] `screenshot/dark/*`、`screenshot/sketch/*` 已是新 UI
- [ ] 無 loading 空白、氣泡遮擋、錯誤對話框入鏡

---

## 3. Git / GitHub 操作（由你執行）

**建議順序：以線性歷史進入 `main`（rebase + `--ff-only`），再於 `main` 打 tag。**

**GitHub 規則**：`main` **不得包含 merge commits**。  
禁止 `git merge feature/...` 直接合併（會觸發 protected branch 規則 `This branch must not contain merge commits`）。

Tag 應指向已進入 main 的最終發行 commit；**push tag 後 CI 才會 Build Release**。

```powershell
# --- A. 在發行分支提交（若尚未 commit）---
git status -sb
git add VERSION release_note/ screenshot/ conf/dependencies.json
# 若功能碼尚未提交，一併 add 對應 frontend/ internal/ 等路徑
git commit -m "chore(release): bump version to vX.Y.Z"
# 可選：先推送發行分支備份（rebase 後需 force-push feature）
# git push origin feature/version-X.Y.Z

# --- B. 更新 main，並將 feature rebase 到 main 之上 ---
git checkout main
git pull origin main
git checkout feature/version-X.Y.Z
git rebase main
# 衝突時：解決後 git add <file> && git rebase --continue

# --- C. fast-forward main（不可 merge，避免 merge commit）---
git checkout main
git merge --ff-only feature/version-X.Y.Z

# --- D. 確認 main 已含發行檔案，且無新的 merge commit ---
git show HEAD:VERSION
git ls-tree --name-only HEAD release_note/vX.Y.Z/
git log --oneline --merges -3

# --- E. 在 main 打 tag 並推送（先 main 後 tag）---
# Tag 必須與 VERSION 一致，例如 VERSION=2.1.1 → v2.1.1
git tag -a vX.Y.Z -m "Release version X.Y.Z"
git push origin main
git push origin vX.Y.Z
```

**注意**
- **禁止** `git merge feature/...` 進 main；必須 rebase + `--ff-only`（或 cherry-pick）
- **先進入 main 再 tag**；不要只在 feature 分支 tag 後就當已發行
- **main 與 tag 都要 push**；只推 main 不會觸發 release workflow
- 若 remote 出現 `Bypassed rule violations` / `must not contain merge commits`：流程用了 merge，應改線性流程
- tag 格式：`v` + `VERSION` 內容（`v2.1.1`，不是 `version-2.1.1`）
- 同一 tag 不可重複推送；要重發請改版號或刪除遠端 tag 後重來
- rebase 後若 main 另有未發布 commit，應重新確認 release notes 是否仍完整
- 不要提交：`*.exe` / `*.zip`、`wincmp-release-only/`、`screenshot/backup/`

---

## 4. CI 流程

### 4.1 Build and Release  
`.github/workflows/release.yml`  
**觸發**：push `v*` tag，或 Actions 手動 `workflow_dispatch`

```text
Checkout
→ setup Go / Node / Wails
→ npm ci (frontend)
→ go run scripts/check_deps.go --check   # 依賴 URL + SHA256
→ node scripts/release.js                # build + 組裝 + 檢查 notes 日期行 + checksums
→ 讀取 release_note/vX.Y.Z/release_notes.md 當 Release body
→ softprops/action-gh-release
   上傳 ../wincmp-release-only/wincmp-vX.Y.Z-win-x64.zip
   上傳 ../wincmp-release-only/WinCMP_vX.Y.Z.exe
```

成功後 GitHub 應有：
- Release：`WinCMP vX.Y.Z`
- Assets：zip + 獨立 exe（自動更新用）

### 4.2 Deploy Website  
`.github/workflows/deploy-website.yml`  
**觸發**：
- push 到 `main` 且變更 `website/**` 或 `release_note/**`
- GitHub Release `published`
- `workflow_dispatch`

```text
Checkout
→ icon.svg → website/favicon.svg
→ cp screenshot/* → website/screenshot/
→ node scripts/generate-release-json.js  # 讀 VERSION + notes 日期行
→ 推 gh-pages
```

官網：`https://wukh1124.github.io/wincmp/`  
（版本號、下載連結、changelog、截圖）

---

## 5. 發布後驗證清單

- [ ] Actions：Build and Release = success
- [ ] Actions：Deploy Website = success
- [ ] GitHub Release 有 zip + exe，body 是 release notes
- [ ] 下載連結可下載
- [ ] 官網 badge 版號正確
- [ ] 官網 changelog 中英文正確
- [ ] 官網截圖是新版
- [ ] App 內「版本更新」能讀到新版本（更新器打 GitHub / raw release notes）

---

## 6. 注意事項

| 項目 | 說明 |
|------|------|
| 內容唯一來源 | 只改 `release_note/vX.Y.Z/release_notes*.md`，不要另寫 CHANGELOG |
| 依賴校驗 | CI 必過 `check_deps --check`；缺 sha256 / cacert 過期會擋整個 release |
| 截圖 | 使用 `task capture` / `node scripts/capture.js`（Wails v3 server 唯讀模式）；CI 不會自動擷圖 |
| 備份目錄 | `screenshot/backup/` 已 gitignore，不需 commit |
| 二進位 | 禁止 commit exe/zip；產物在 `wincmp-release-only/`（倉庫外） |
| push / tag | 僅人工執行；Agent 只產指令與檔案 |
| 同步順序 | 先 push 程式碼，再打 tag；避免 tag 指到舊 commit |

---

## 7. 錯誤應對

### 7.1 Build and Release 失敗在 `check_deps`

```powershell
go run scripts/check_deps.go --check
# 需重算 hash
go run scripts/check_deps.go --update --force
git add conf/dependencies.json
git commit -m "chore(deps): refresh dependency checksums"
git push origin main
```

- **cacert SHA 不匹配**：上游更新過，改 version 標示 + 新 sha256  
- **大檔逾時 / EOF**：`scripts/check_deps.go` 已有 600s + 重試；仍失敗再查網路或換鏡像  
- **tag 已存在但 Release 失敗**：修完後用 Actions 對該 workflow `Re-run`，或 `workflow_dispatch`；不必急著刪 tag（除非 tag 指錯 commit）

### 7.2 Release 建立了但 assets 缺 zip/exe

- 看 job log：`Run Release Script` / `Create GitHub Release`
- 常見：`scripts/release.js` 找不到 `wails3`、7-Zip、`build/bin/WinCMP.exe`
- 修好後 re-run workflow，讓 action 重新上傳 assets

### 7.3 官網版本號 / changelog 沒更新

1. 確認 `VERSION` 已是新值  
2. 確認 `release_note/vX.Y.Z/release_notes*.md` 已 push 到 main，且含發布日期行  
3. Actions → Deploy Website → Re-run（腳本讀 VERSION + notes 日期）  
4. 瀏覽器強制重新整理（CDN/快取）

> App 內建更新檢查走 GitHub `releases/latest`，與官網 json 無關；tag + GitHub Release 正確即可被客戶端看到。  
> `release_info.json` 已移除，請勿再建立。

### 7.4 官網截圖仍是舊圖

1. 確認 `screenshot/dark`、`screenshot/sketch` 已更新並 **commit + push**  
2. 確認 Deploy Website 有跑（會 `cp screenshot/*`）  
3. 需要時手動 `workflow_dispatch` 觸發部署

### 7.5 Validator 失敗

| 訊息 | 處理 |
|------|------|
| 找不到 release_notes | 由 Agent/skill 先寫 notes，或檢查目錄名 `vX.Y.Z` |
| 分類不在白名單 | 只用 §2.1 的 7 種 `###` 標題 |
| notes 過短 | 補齊 What's Changed 實質內容，勿留 stub 上線 |
| notes 缺少發布日期行 | 補上 `Release date: YYYY-MM-DD` / `發布日期：YYYY-MM-DD` |

### 7.6 截圖腳本失敗

| 訊息 | 處理 |
|------|------|
| 找不到 VERSION / 無法定位專案根目錄 | 在專案根目錄執行 `node scripts/capture.js` |
| 無法連線至 Wails v3 server | 確認 34115 埠口未被佔用，或改用 `--url http://localhost:<port>` |
| Playwright 失敗 | `cd frontend` 後 `npx playwright install chromium` |

### 7.7 打錯 tag / 要撤回

```powershell
# 僅在尚未被他人依賴、且你確定要重來時執行
git tag -d vX.Y.Z
git push origin :refs/tags/vX.Y.Z
# 修正內容後重新打 tag 並 push
```

GitHub 上若已建立錯誤 Release，到 Releases 頁刪除該 Release 再重建。

---

## 8. 目錄速查

| 路徑 | 用途 |
|------|------|
| `VERSION` | 版號唯一來源 `x.y.z`（CI 發版 + 官網 release.json 皆以此為準） |
| `release_note/vX.Y.Z/release_notes.md` | 英文對外說明（含 `Release date: YYYY-MM-DD`） |
| `release_note/vX.Y.Z/release_notes_zh.md` | 繁中對外說明（含 `發布日期：YYYY-MM-DD`） |
| `release_note/vX.Y.Z/audit_commits.md` | 內部稽核 |
| `release_note/archives/` | 歷史 CHANGELOG（只讀） |
| `screenshot/{dark,sketch}/` | 官網目前截圖（要 commit） |
| `screenshot/backup/v*/` | 舊圖備份（不 commit） |
| `conf/dependencies.json` | 依賴版本 + SHA256（CI 校驗） |
| `.agents/skills/wincmp-release/` | 發布 skill 與 validator |
| `.github/workflows/release.yml` | 打包 + GitHub Release |
| `.github/workflows/deploy-website.yml` | 官網部署 |

---

## 9. 一句話流程

```text
功能完成
→ 通知 Agent 走 wincmp-release skill
→ 審核 release notes + git diff
→ task capture (node scripts/capture.js)
→ task release (scripts/release.js) / validator
→ 人工 git commit（發行分支）
→ rebase feature 到 main + ff-only（禁止 merge commit）
→ 在 main 打 tag vX.Y.Z
→ push main → push tag
→ CI Build Release + Deploy Website
→ 驗證 GitHub Release 與官網
```
