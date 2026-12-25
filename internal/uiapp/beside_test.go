package uiapp

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

func TestBesideKeepsTheMainWindow(t *testing.T) {
	defer func() { besides.list = nil; besides.n.Store(0) }()
	a := &App{}
	a.settings.QuitOnClose = true
	if a.closeHides(false) {
		t.Fatal("alone, closing quits")
	}
	v := &App{viewer: true, besideState: besideState{beside: true}}
	besides.list = []*App{v}
	besides.n.Store(1)
	if !a.closeHides(false) {
		t.Fatal("with a desktop open beside it, closing the main window must not end that")
	}
	if a.closeHides(true) {
		t.Fatal("quitting closes it for real")
	}
	v.besideClosed()
	if len(besides.list) != 0 || besides.n.Load() != 0 {
		t.Fatalf("still listed: %v", besides.list)
	}
}

// One player, several windows: the one clicked last is heard, and closing it hands the sound on.
func TestSoundGoesToOneWindow(t *testing.T) {
	defer func() { besides.list, soundOwner = nil, nil }()
	soundOwner = nil
	show := func() *App {
		return &App{viewer: true, besideState: besideState{beside: true}, mode: modeWindowStream,
			activeWindow: &protocol.WindowInfo{WindowID: 1}}
	}
	first, second := show(), show()
	besides.list = []*App{first, second}
	first.claimSound()
	second.claimSound()
	if soundOwner != second {
		t.Fatal("the window opened last should be heard")
	}
	(&App{}).claimSound() // the main window, showing no picture
	if soundOwner != second {
		t.Fatal("a window without a picture took the sound")
	}
	second.mode, second.activeWindow = modeBrowser, nil
	second.letSoundGo()
	if soundOwner != first {
		t.Fatal("the other picture should be heard again")
	}
}

// Two desktops share a process: one leaving the front doesn't take back what the other says it shows.
func TestBesideSaysWhatItShowsForItself(t *testing.T) {
	dir := t.TempDir()
	viewer := func(id uint32) *App {
		return &App{viewer: true, besideState: besideState{beside: true}, configDir: dir, mode: modeWindowStream,
			snapshot:     protocol.StateSnapshot{Host: protocol.HostInfo{HostID: "a"}},
			activeWindow: &protocol.WindowInfo{WindowID: id}, streamBitmap: new(ui.Bitmap)}
	}
	one, two := viewer(5), viewer(6)
	one.noteViewerSeen(true)
	two.noteViewerSeen(true)
	one.noteViewerSeen(false)
	if got := readViewerSeen(one.viewerSeenDir()); len(got) != 1 || got[0].Window != 6 {
		t.Fatalf("in front: %v, want window 6", got)
	}
}
