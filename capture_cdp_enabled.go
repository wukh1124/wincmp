//go:build capture_cdp

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const isCaptureCDPMode = true

// configureCaptureCDPWindowsOptions 僅在編譯截圖專用的 `-tags capture_cdp` 執行檔時生效：
// 1. 驗證 WINCMP_CDP_PORT (1024-65535) 並傳入 WebView2 --remote-debugging-port
// 2. 透過 WINCMP_WEBVIEW_USERDATA 將 WebView2 使用者資料隔離至暫存目錄，避免污染本機設定
func configureCaptureCDPWindowsOptions(opts *application.WindowsOptions) {
	if opts == nil {
		return
	}
	if portStr := strings.TrimSpace(os.Getenv("WINCMP_CDP_PORT")); portStr != "" {
		if port, err := strconv.Atoi(portStr); err == nil && port >= 1024 && port <= 65535 {
			opts.AdditionalBrowserArgs = append(
				opts.AdditionalBrowserArgs,
				fmt.Sprintf("--remote-debugging-port=%d", port),
			)
		}
	}
	if userDataDir := strings.TrimSpace(os.Getenv("WINCMP_WEBVIEW_USERDATA")); userDataDir != "" {
		cleaned := filepath.Clean(userDataDir)
		if filepath.IsAbs(cleaned) {
			_ = os.MkdirAll(cleaned, 0755)
			opts.WebviewUserDataPath = cleaned
		}
	}
}
