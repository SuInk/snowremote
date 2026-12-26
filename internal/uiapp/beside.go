package uiapp

import (
	"log"
	"slices"
	"sync/atomic"

	"github.com/egoist/mygo"

	"anyremote/internal/platform"
)

// MARK: - A whole desktop, in another window of this app
//
// On the Mac another computer's desktop opens as a viewer (viewer.go) within this process: one icon
// in the Dock, and ⌘` and the Window menu go between the two. An app's window still gets a process of
// its own there, for the Dock to show that app's icon.

type besideState struct {
	beside bool                   // this is one of besides
	vdec   *platform.VideoDecoder // for this window's stream
}

// besides are the windows open beside the first one: desktops beside the main window, and in the
// process of a remote app (app_viewers.go) that app's other windows. list and first belong to the
// main thread.
var besides struct {
	n     atomic.Int32 // len(list), for other goroutines
	list  []*App
	first *App // the viewer a remote app's process started with, while open; nil in the main app
	// quitAfter: the first window was closed, which is to quit the app: once these are closed too.
	quitAfter bool
}

// openViewers are the viewers of this process.
func openViewers() []*App {
	if besides.first == nil {
		return besides.list
	}
	return append([]*App{besides.first}, besides.list...)
}

// viewerWith is the viewer that shows id, a window or display of the computer at ep, or has it in a
// tab, whose place is given then (-1: it is about to be shown). ep "": all are of that computer.
func viewerWith(ep string, id uint32) (v *App, tab int) {
	for _, v := range openViewers() {
		if ep != "" && v.endpointInput != ep {
			continue
		}
		if i := v.viewerTabOf(id); i >= 0 {
			return v, i
		}
		if v.autoOpenWinID == id || v.activeWindow != nil && v.activeWindow.WindowID == id {
			return v, -1
		}
	}
	return nil, -1
}

// comeForward brings a viewer to the front, on its tab at i.
func (a *App) comeForward(i int) {
	if i >= 0 && i != a.viewerTab {
		a.runUI(func() {
			if i < len(a.viewerTabs) {
				a.chooseViewerTab(i)
			}
		})
	}
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	a.win.Focus()
}

// openBeside shows id, a display or window of the computer at ep, in the window that has it already
// if there is one.
func (a *App) openBeside(ep string, id uint32) {
	same := ep
	if besides.first != nil {
		same = "" // a remote app's process has one computer, by whichever address
	}
	if v, tab := viewerWith(same, id); v != nil {
		v.comeForward(tab)
		return
	}
	v, err := New(Options{Viewer: true, Beside: true, ConfigDir: a.configDir, InitialEndpoint: ep, AutoOpenWindowID: id})
	if err != nil {
		log.Printf("viewer: %v", err)
		a.errorBanner = err.Error()
		return
	}
	v.zoomFrom(a, id)
	besides.list = append(besides.list, v)
	besides.n.Store(int32(len(besides.list)))
	v.AttachWindow(v.NewWindow())
	v.zoomIn()
}

// besideClosed follows the window of a being closed, on the main thread.
func (a *App) besideClosed() {
	besides.list = slices.DeleteFunc(besides.list, func(v *App) bool { return v == a })
	besides.n.Store(int32(len(besides.list)))
	if len(besides.list) == 0 && besides.quitAfter {
		mygo.App.Quit()
	}
}

// shownIn is the App whose window w is: a's, the main one, unless it is one beside it.
func (a *App) shownIn(w *mygo.Window) *App {
	for _, v := range besides.list {
		if w != nil && v.win == w {
			return v
		}
	}
	return a
}

// Suspend is OnAppSuspendOrExit for every window, before the computer sleeps or the app quits.
func (a *App) Suspend() {
	a.OnAppSuspendOrExit()
	for _, v := range besides.list {
		v.OnAppSuspendOrExit()
	}
}

// soundOwner is the window whose computer is heard: there is one player, and two computers at once
// would be noise. nil: whichever wants to. Main thread.
var soundOwner *App

// claimSound gives the sound to a's window, which shows a picture and was opened or clicked.
func (a *App) claimSound() {
	if a.mode != modeWindowStream || soundOwner == a {
		return
	}
	was := soundOwner
	soundOwner = a
	if was != nil {
		was.syncAudio() // stops it, before a's starts
	}
	a.syncAudio()
}

// letSoundGo leaves the sound to another window that shows a picture.
func (a *App) letSoundGo() {
	if soundOwner != a {
		return
	}
	a.syncAudio() // stops its own, before another's starts
	soundOwner = nil
	for _, v := range slices.Backward(openViewers()) {
		if v != a && v.mode == modeWindowStream {
			v.claimSound()
			return
		}
	}
}
