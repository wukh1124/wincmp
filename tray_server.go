//go:build server || capture_cdp

package main

// setupSystray 在 headless server 模式下不啟動系統托盤
func (a *App) setupSystray() {}

// updateTrayMenu 在 headless server 模式下為 no-op
func (a *App) updateTrayMenu() {}

// quitApp 在 headless server 模式下直接關閉 Wails 應用程式
func (a *App) quitApp() {
	a.quittingMu.Lock()
	a.quitting = true
	a.quittingMu.Unlock()
	a.quitApplication()
}
