package uiapp

import (
	"image/color"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// A window read in a viewer, another process, doesn't stay 待回复 in the main window.
func TestSeenInViewer(t *testing.T) {
	dir := t.TempDir()
	host := protocol.StateSnapshot{Host: protocol.HostInfo{HostID: "a"}}
	viewer := &App{viewer: true, desktop: true, configDir: dir, mode: modeWindowStream, snapshot: host,
		activeWindow: &protocol.WindowInfo{WindowID: 5}, streamBitmap: new(ui.Bitmap)}
	main := &App{desktop: true, configDir: dir, mode: modeBrowser, page: navDevices}
	say := func(id string, st protocol.AIStatus) aiShown {
		w := protocol.WindowInfo{WindowID: 5, AIStatus: st}
		main.noteAIStatus(protocol.StateSnapshot{Host: protocol.HostInfo{HostID: id}, Apps: []protocol.AppEntry{{Windows: []protocol.WindowInfo{w}}}})
		return main.windowShown(w)
	}
	finish := func(id string) aiShown { say(id, protocol.AIWorking); return say(id, protocol.AIIdle) }
	now := func() aiShown {
		main.clearViewerSeen(readViewerSeen(main.viewerSeenDir()))
		return main.windowShown(protocol.WindowInfo{WindowID: 5, AIStatus: protocol.AIIdle})
	}
	want := func(what string, got, want aiShown) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: %q, want %q", what, got.text(), want.text())
		}
	}

	want("no viewer", finish("a"), aiWaiting)
	viewer.noteViewerSeen(false)
	want("a viewer behind other windows", now(), aiWaiting)
	viewer.noteViewerSeen(true)
	want("brought to the front", now(), aiIdle)
	want("finished in front", finish("a"), aiIdle)
	viewer.noteViewerSeen(false)
	want("finished once behind again", finish("a"), aiWaiting)

	// Another tab, another computer.
	viewer.activeWindow = &protocol.WindowInfo{WindowID: 6}
	viewer.noteViewerSeen(true)
	want("another tab", now(), aiWaiting)
	viewer.activeWindow = &protocol.WindowInfo{WindowID: 5}
	viewer.noteViewerSeen(true)
	want("another computer's window 5", finish("b"), aiWaiting)
	want("back", finish("a"), aiIdle)

	// A viewer that crashed leaves its file.
	files, _ := filepath.Glob(filepath.Join(main.viewerSeenDir(), "*.json"))
	if len(files) != 1 {
		t.Fatalf("files %v", files)
	}
	age := func(d time.Duration) { at := time.Now().Add(-d); _ = os.Chtimes(files[0], at, at) }
	age(viewerSeenStale + time.Second)
	want("left behind", finish("a"), aiWaiting)
	viewer.noteViewerSeen(true)
	want("touched again", now(), aiIdle)
	age(2 * time.Minute)
	readViewerSeen(main.viewerSeenDir())
	if _, err := os.Stat(files[0]); err == nil {
		t.Fatal("an old file stays")
	}
	viewer.noteViewerSeen(true) // written anew
	want("after it was removed", finish("a"), aiIdle)
	viewer.noteViewerSeen(false)
	if _, err := os.Stat(files[0]); err == nil {
		t.Fatal("the file outlives the viewer")
	}
}

// fakeClaude is a computer whose Claude window is doing what the test says.
type fakeClaude struct {
	*fakeComputer
	doing atomic.Value
}

func (f *fakeClaude) AIStatus(uint32) protocol.AIStatus { return f.doing.Load().(protocol.AIStatus) }

// The same over a real connection: the main window's 窗口 page while a viewer shows the window.
func TestSeenInViewerOverConnection(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a host")
	}
	const id = 801
	plat := &fakeClaude{fakeComputer: newFakeComputer(color.RGBA{160, 70, 50, 255},
		protocol.WindowInfo{WindowID: id, PID: 9101, AppName: "Claude", BundleID: "com.anthropic.claudefordesktop",
			Title: "Claude — Notes", Bounds: protocol.Rect{Width: 1440, Height: 900}})}
	plat.doing.Store(protocol.AIWorking)
	_, ep := startFakeHost(t, plat)
	dir := t.TempDir()
	open := func() (*App, *ui.Tester) {
		app, err := New(Options{ConfigDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(app.cleanup)
		return app, ui.NewTesterWith(app.View, 1100, 700, ui.TesterOptions{})
	}
	main, mainT := open()
	viewer, viewerT := open()
	trustOn(t, main, ep, "886644")
	main.connectToEndpoint(ep)
	viewer.connectToEndpoint(ep)
	front := false
	shows := func(what, name string, want aiShown) {
		t.Helper()
		var got aiShown
		if !pump(t, mainT, 12*time.Second, func() bool {
			viewerT.Frame()
			if viewer.viewer {
				viewer.noteViewerSeen(front)
			}
			main.watchViewerSeen()
			for _, app := range main.snapshot.Apps {
				for _, w := range app.Windows {
					if w.WindowID == id {
						got = main.windowShown(w)
					}
				}
			}
			return got == want
		}) {
			t.Fatalf("%s: %q, want %q", what, got.text(), want.text())
		}
		saveSnap(t, mainT, name)
	}
	main.page = navWindows
	shows("working", "seen-1-working.png", aiWorking)
	if !pump(t, viewerT, 5*time.Second, func() bool { return viewer.conn != nil && len(viewer.snapshot.Apps) > 0 }) {
		t.Fatal("the viewer isn't connected")
	}
	viewer.viewer = true
	viewer.viewerOpenTarget(viewer.snapshot, id)
	if !pump(t, viewerT, 5*time.Second, func() bool { return viewer.streamBitmap != nil }) {
		t.Fatal("no picture in the viewer")
	}

	plat.doing.Store(protocol.AIIdle)
	shows("done, the viewer behind other windows", "seen-2-waiting.png", aiWaiting)
	front = true
	shows("the viewer brought to the front", "seen-3-seen.png", aiIdle)
	plat.doing.Store(protocol.AIWorking)
	shows("working again", "seen-4-working.png", aiWorking)
	plat.doing.Store(protocol.AIIdle)
	shows("done in front of the user", "seen-5-seen.png", aiIdle)
}
