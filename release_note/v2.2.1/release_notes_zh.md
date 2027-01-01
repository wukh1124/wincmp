# WinCMP v2.2.1

發布日期：2027-01-02

此版本帶來全新內建的 **PHP CLI 環境與 IDE / 終端機一鍵整合**工具，同步優化多主題彈窗視覺與操作體驗，並修正 PHP 8.5 OPcache 警告、Windows 埠口偵測與 Python 中文日誌亂碼問題。

## What's Changed

### Added
- **PHP CLI 環境與 IDE / 終端機一鍵整合**：新增 PHP CLI 管理工具，可自由指定預設終端機 PHP 版本與自訂別名，並一鍵整合至 VS Code、Cursor、Windsurf、Antigravity、自訂免安裝編輯器，以及 PowerShell、Windows Terminal（CMD）、Git Bash 與使用者環境變數；修改設定前會自動備份，並支援隨時取消整合與背景自動同步。
- **儀表板快速切換預設 PHP CLI**：於儀表板與系統設定新增目前預設 PHP CLI 狀態顯示與一鍵切換入口，支援隨時停用管理環境，切換版本立即生效。

### Changed
- **優化多主題彈窗視覺與頁面排版**：調整各式管理與提示彈窗在深色與手繪主題下的不透明背景與邊框層次，並重構系統設定與 CLI 管理視窗的分類篩選、長路徑折疊與狀態提示，操作更清晰直覺。

### Fixed
- **修正 PHP 8.5 等內建 OPcache 版本的啟動警告**：當所選 PHP 版本已內建 OPcache 時自動略過重複載入，消除啟動 PHP 與執行 Composer 時的擴充載入錯誤訊息。
- **修正 Windows 埠口衝突偵測與 Python 日誌亂碼**：改進埠口檢查以正確識別 Windows 系統保留埠與權限限制造成的不可用狀態，同時為 Python 專案強制套用 UTF-8 輸出，解決日誌視窗中文亂碼問題。

### Dependencies
- **更新內建依賴元件版本**：升級 Mailpit 至 1.35.1，並將 PHP 8.2–8.5 的 Redis 擴充模組（`php_redis`）升級至 6.4.0。

## Getting Started
1. 下載 `wincmp-v2.2.1-win-x64.zip`。
2. 解壓縮至您系統中的任何資料夾。
3. 按兩下 `WinCMP.exe` 啟動控制面板。
4. 從 v2.2.0 升級：可直接使用應用程式內建更新器，更新器會先以 SHA-256 比對 `checksums.txt` 後再替換 `WinCMP.exe`。
