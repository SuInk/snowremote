package uiapp

import (
	"runtime"
	"sync/atomic"

	"github.com/egoist/mygo"
)

// MARK: - Closing the window (macOS)
//
// Closing the window puts the app away in the menu bar (tray.go), so that this Mac can still be
// controlled; the menu bar icon, the Dock icon or opening the app again brings it back. Quitting
// (⌘Q, the menus) quits. 设置 › 通用 turns it off.

// windowHidden is whether the window is put away.
var windowHidden atomic.Bool

func (a *App) stayInMenuBar(win *mygo.Window) {
	if runtime.GOOS != "darwin" {
		return // no menu bar icon to come back from
	}
	quitting := false // all of these are called on the main thread
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { quitting = true })
	mygo.App.OnQuitCanceled(func() { quitting = false })
	win.OnClose(func(e *mygo.CloseEvent) {
		if !a.closeHides(quitting) {
			return
		}
		e.PreventDefault()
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
	win.OnShow(func() { windowHidden.Store(false) })
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			a.runUI(a.bringForward)
		}
	})
}

// closeHides is whether closing the window only puts it away.
func (a *App) closeHides(quitting bool) bool {
	return !quitting && !a.settings.QuitOnClose && a.tray != nil
}

// hideWindow puts the window away. Nobody watches it then: the remote picture, its sound and the
// previews of other computers stop, while connections, terminals and forwarded ports stay.
func (a *App) hideWindow() {
	a.leaveStreamIfOpen()
	a.syncAudio()
	a.stopAllPeeks()
	windowHidden.Store(true)
	if a.win != nil {
		a.win.Hide()
	}
}

// StartHidden starts the app put away. Call it right after AttachWindow.
func (a *App) StartHidden() { a.hideWindow() }
