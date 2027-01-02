package uiapp

import (
	"errors"
	"log"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

type loginSystem interface {
	OpenAtLogin() bool
	SetOpenAtLogin(bool) error
}

// Apply the default only on an installed app's first launch. In particular,
// login_item_set in 0.2.23 meant "already handled", not "enabled".
func (a *App) OpenAtLoginByDefault() {
	if a.settings.LoginItemSet || !mygo.App.IsPackaged() || mygo.IsDev() || !installedAt(runtime.GOOS, runningBundle()) {
		return
	}
	if err := a.initLoginItem(mygo.App); err != nil {
		log.Printf("open at login: %v", err)
	}
}

func (a *App) initLoginItem(system loginSystem) error {
	if a.settings.LoginItemSet {
		return nil // never undo a decision in system settings
	}
	if !system.OpenAtLogin() {
		return a.changeLoginItem(system, true)
	}
	a.settings.LoginItemSet = true
	a.saveSettings()
	return nil
}

// Some systems require a separate approval. Show the effective state even
// if the registration call succeeded or the user changed it outside the app.
func (a *App) changeLoginItem(system loginSystem, want bool) error {
	on := want
	if system != nil {
		err := system.SetOpenAtLogin(want)
		on = system.OpenAtLogin()
		a.loginItem = &on
		if err != nil {
			return err
		}
		if on != want {
			return errors.New(tr("登录启动设置未生效，请检查系统设置"))
		}
	} else {
		a.loginItem = &on // UI preview
	}
	a.settings.LoginItemSet = true
	a.saveSettings()
	return nil
}

// installedAt is whether the app is where it stays. On a Mac it also runs from the disk image it came
// in, or from a build's folder, which must not become the login item.
func installedAt(goos, bundle string) bool {
	return goos != "darwin" || strings.Contains(bundle, "/Applications/")
}

// Only an explicit opt-in changes the user's independent close preference.
func (a *App) changeLoginPreference(system loginSystem, on, tray bool) error {
	if err := a.changeLoginItem(system, on); err != nil {
		return err
	}
	if on && tray && a.settings.QuitOnClose {
		a.settings.QuitOnClose = false
		a.saveSettings()
	}
	return nil
}
