package uiapp

import (
	"log"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

// OpenAtLoginByDefault turns 开机时打开 on, once: a computer that restarts can then be reached again.
// Turned off afterwards, in 设置 or in the system's own settings, it stays off.
func (a *App) OpenAtLoginByDefault() {
	if a.settings.LoginItemSet || !mygo.App.IsPackaged() || mygo.IsDev() || !installedAt(runtime.GOOS, runningBundle()) {
		return
	}
	a.settings.LoginItemSet = true
	a.saveSettings()
	if mygo.App.OpenAtLogin() {
		return
	}
	if err := mygo.App.SetOpenAtLogin(true); err != nil {
		log.Printf("open at login: %v", err)
	}
	a.loginItem = nil // ask the system again
}

// installedAt is whether the app is where it stays. On a Mac it also runs from the disk image it came
// in, or from a build's folder, which must not become the login item.
func installedAt(goos, bundle string) bool {
	return goos != "darwin" || strings.Contains(bundle, "/Applications/")
}
