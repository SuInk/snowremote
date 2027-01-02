package uiapp

import (
	"runtime"
	"sync/atomic"

	"github.com/egoist/mygo"
)

// MARK: - Closing the window
//
// Closing the window puts the app away, so that this computer can still be controlled: in the menu
// bar on a Mac and the tray on Windows and Linux (tray.go), minimized when no tray host is
// available. The icon or opening the app again brings it back. Quitting (⌘Q, the
// menus) quits. 设置 › 通用 turns it off.

// windowHidden is whether the window is put away.
var windowHidden atomic.Bool

func (a *App) stayInMenuBar(win *mygo.Window) {
	if !isDesktopOS() {
		return
	}
	quitting := false // all of these are called on the main thread
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { quitting = true })
	mygo.App.OnQuitCanceled(func() { quitting = false })
	win.OnClose(func(e *mygo.CloseEvent) {
		if !a.closeHides(quitting) {
			return
		}
		e.PreventDefault()
		besides.quitAfter = a.settings.QuitOnClose
		if !a.trayAvailable() {
			win.Minimize()
			return
		}
		if win.IsFullScreen() {
			// Hidden in full screen, a window leaves its black space behind.
			var off func()
			off = win.OnLeaveFullScreen(func() {
				off()
				a.hideWindow()
			})
			win.SetFullScreen(false)
			return
		}
		a.hideWindow()
	})
	win.OnShow(a.mainWindowShown)
	if runtime.GOOS == "darwin" {
		// Other windows (including remote desktops) share the Dock icon.
		// Closing the last of them can leave just the menu bar item.
		win.OnClosed(mygo.App.OnWindowCreated(func(other *mygo.Window) {
			other.OnShow(a.syncMenuBarDock)
			other.OnHide(a.syncMenuBarDock)
			other.OnClosed(a.syncMenuBarDock)
		}))
	}
	// Opened again on Windows and Linux (main.go lets one instance run).
	mygo.App.OnSecondInstance(func([]string, string) { a.runUI(a.bringForward) })
	mygo.App.OnActivate(func(visible bool) {
		// A desktop open beside the main window counts as a visible one.
		if !visible || windowHidden.Load() || win.IsMinimized() {
			a.runUI(a.bringForward)
		}
	})
}

// closeHides is whether closing the window only puts it away.
func (a *App) closeHides(quitting bool) bool {
	if besides.n.Load() > 0 && !quitting {
		return true // it isn't the last window: with QuitOnClose the app quits once those are closed
	}
	return !quitting && !a.settings.QuitOnClose && (a.tray != nil || a.trayFailed || runtime.GOOS == "linux" || !hasTray(runtime.GOOS))
}

// A Linux indicator can exist even when no panel can display it.
func (a *App) trayAvailable() bool {
	return a.tray != nil && (runtime.GOOS != "linux" || a.linuxTrayHost)
}

// hasTray is whether the app can show an icon in the menu bar or system tray.
func hasTray(goos string) bool { return goos == "darwin" || goos == "windows" || goos == "linux" }

// hideWindow puts the window away. Nobody watches it then: the remote picture, its sound and the
// previews of other computers stop, while connections, terminals and forwarded ports stay.
func (a *App) hideWindow() {
	a.leaveStreamIfOpen()
	a.syncAudio()
	a.stopAllPeeks()
	a.releaseHiddenBitmaps()
	windowHidden.Store(true)
	if a.win != nil {
		a.win.Hide()
		a.syncMenuBarDock()
	}
}

func (a *App) mainWindowShown() {
	windowHidden.Store(false)
	besides.quitAfter = false
	a.syncMenuBarDock()
}

// syncMenuBarDock runs on the UI thread. Never take away the Dock entry
// without a working menu bar item to bring the window back.
func (a *App) syncMenuBarDock() {
	if runtime.GOOS != "darwin" || a.tray == nil || a.win == nil || a.win.IsDestroyed() {
		return
	}
	policy := mygo.ActivationPolicyRegular
	if windowHidden.Load() && !a.settings.QuitOnClose {
		policy = mygo.ActivationPolicyAccessory
		for _, w := range mygo.Windows() {
			// A minimized window still has a Dock entry to restore it from.
			if w != a.win && w.IsVisible() {
				policy = mygo.ActivationPolicyRegular
				break
			}
		}
	}
	if mygo.App.ActivationPolicy() != policy {
		mygo.App.SetActivationPolicy(policy)
	}
}

// releaseHiddenBitmaps drops decoded in-memory preview/wallpaper/thumbnail bitmaps while the main
// window is hidden in the tray; they reload on demand from disk or the host when shown again.
func (a *App) releaseHiddenBitmaps() {
	a.screenPeek = nil
	a.wallpapers = nil
	a.thumbs = nil
	a.viewerStills = nil
	// The offline history also references screenPeek bitmaps. Reload screens
	// from the record store, but keep window JPEGs: a retained connection can
	// suppress unchanged thumbnails, and reconnect reads lastWindows directly.
	a.lastScreens = nil
	for _, saved := range a.lastWindows {
		if saved != nil {
			for i := range saved.Windows {
				saved.Windows[i].bmp = nil
			}
		}
	}
}

// StartHidden starts the app put away. Call it right after AttachWindow.
func (a *App) StartHidden() { a.hideWindow() }

func (a *App) startInTray() bool {
	return Windows7Build() && !a.viewer && mygo.App.WasOpenedAtLogin()
}

// A hidden window is useful only if the user can bring it back.
func (a *App) FinishLoginLaunch() {
	if !a.startInTray() {
		return
	}
	a.syncTray()
	if a.tray == nil {
		a.bringForward()
		return
	}
	a.hideWindow()
}
