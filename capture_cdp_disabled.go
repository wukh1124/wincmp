//go:build !capture_cdp

package main

import "github.com/wailsapp/wails/v3/pkg/application"

const isCaptureCDPMode = false

// configureCaptureCDPWindowsOptions 在正式版與一般開發版中為 no-op，確保不暴露遠端除錯埠
func configureCaptureCDPWindowsOptions(_ *application.WindowsOptions) {}
