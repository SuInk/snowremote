//go:build linux && !android

package uiapp

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

func (a *App) startTray() { go a.watchLinuxTray() }

// MyGo may successfully create a fallback GtkStatusIcon on a desktop that
// never displays it. Check the panel off the UI thread, including after a
// shell restart, on the same cadence as the Windows tray refresh.
func (a *App) watchLinuxTray() {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		bus, err := dbus.SessionBus()
		active := err == nil && linuxTrayHostRegistered(a.scanCtx, bus)
		if a.scanCtx.Err() != nil {
			return
		}
		a.runUI(func() {
			a.linuxTrayHost = active
			if active {
				a.syncTray()
			}
			if !a.trayAvailable() && windowHidden.Load() && a.win != nil {
				// Clear windowHidden before restoring so WMs that do not fire OnShow
				// on ShowInactive()+Minimize() cannot re-trigger this every 2 seconds.
				windowHidden.Store(false)
				// Keep the indicator: MyGo resumes it when the watcher returns.
				a.win.ShowInactive()
				a.win.Minimize()
			}
		})
		select {
		case <-a.scanCtx.Done():
			return
		case <-tick.C:
		}
	}
}

func linuxTrayHostRegistered(parent context.Context, bus *dbus.Conn) bool {
	const watcher = "org.kde.StatusNotifierWatcher"
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	var value dbus.Variant
	obj := bus.Object(watcher, "/StatusNotifierWatcher")
	err := obj.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", dbus.FlagNoAutoStart,
		watcher, "IsStatusNotifierHostRegistered").Store(&value)
	return err == nil && value.Value() == true
}
