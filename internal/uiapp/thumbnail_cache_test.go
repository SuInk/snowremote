package uiapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

func TestThumbnailLifetime(t *testing.T) {
	a := &App{}
	data := paperJPEG()
	post := func(f func()) { f() }
	a.thumbSeen = map[uint32]bool{1: true, 2: true, 3: true}
	a.stillJPEG = map[uint32][]byte{1: data, 2: data, 3: data}
	for id := range a.thumbSeen {
		a.onThumbnail(protocol.WindowThumbnail{WindowID: id, JPEG: data}, post)
	}
	if len(a.thumbs) != 3 {
		t.Fatal("missing requested thumbnails")
	}
	display := protocol.DisplayStreamFlag | uint32(1)
	a.thumbs[display] = a.thumbs[1]
	a.pruneThumbnails(protocol.StateSnapshot{
		Apps:     []protocol.AppEntry{{Windows: []protocol.WindowInfo{{WindowID: 1}, {WindowID: 2, Minimized: true}}}},
		Displays: []protocol.DisplayInfo{{DisplayID: display}},
	}, a.stillJPEG)
	a.onThumbnail(protocol.WindowThumbnail{WindowID: 3, JPEG: data}, post)
	if len(a.thumbs) != 2 || a.thumbs[1] == nil || a.thumbs[display] == nil ||
		len(a.thumbSeen) != 1 || !a.thumbSeen[1] || len(a.stillJPEG) != 2 || a.stillJPEG[1] == nil || a.stillJPEG[2] == nil {
		t.Fatal("closed or minimized windows retained, or active previews dropped")
	}
	a.screenPeek = map[string]*ui.Bitmap{"studio": a.thumbs[display]}
	a.peekAt, a.thumbAt = time.Now(), time.Now()
	a.disconnectRemote()
	if len(a.thumbs)+len(a.stillJPEG)+len(a.thumbSeen) != 0 || !a.peekAt.IsZero() || !a.thumbAt.IsZero() {
		t.Fatal("session thumbnails survived disconnect")
	}
	if a.screenPeek["studio"] == nil {
		t.Fatal("saved device preview lost on disconnect")
	}
}

func TestOfflineWallpaperSkipsScreenDecode(t *testing.T) {
	a := &App{configDir: t.TempDir()}
	pc := sideComputer{id: "studio", ep: "192.0.2.1:7890"}
	wall, err := ui.DecodeBitmap(paperJPEG())
	if err != nil {
		t.Fatal(err)
	}
	a.wallpapers = map[string]*ui.Bitmap{pc.id: wall}
	saveScreenPeek(a.configDir, pc.ep, paperJPEG())
	if a.previewOf(pc) != wall || len(a.screenPeek) != 0 {
		t.Fatal("offline wallpaper should not load the screen behind it")
	}
	delete(a.wallpapers, pc.id)
	if a.previewOf(pc) == nil {
		t.Fatal("missing screen fallback")
	}
}

func TestDiscardDecodedFrameWithStream(t *testing.T) {
	for _, leave := range []func(*App){(*App).leaveStreamToBrowser, (*App).disconnectRemote} {
		a := &App{mode: modeWindowStream, streamBitmap: &ui.Bitmap{}, streamFrame: &ui.YUVImage{}}
		leave(a)
		if a.streamFrame != nil || a.streamBitmap != nil {
			t.Fatal("retained last decoded frame after leaving the stream")
		}
	}
}

func TestRestoreThumbnailDoesNotReplaceFreshReply(t *testing.T) {
	a := &App{pendingUI: make(chan func(), 1)}
	a.thumbSeen = map[uint32]bool{1: true}
	restore := func() func() {
		t.Helper()
		a.restoreThumbnail(1, paperJPEG())
		select {
		case apply := <-a.pendingUI:
			return apply
		case <-time.After(3 * time.Second):
			t.Fatal("no restored thumbnail")
			return nil
		}
	}
	restore()()
	if a.thumbs[1] == nil {
		t.Fatal("missing preview for unchanged window")
	}
	apply := restore()
	fresh := &ui.Bitmap{}
	a.thumbs[1] = fresh
	apply()
	if a.thumbs[1] != fresh {
		t.Fatal("restored thumbnail overwrote a fresh reply")
	}
	apply = restore()
	a.disconnectRemote()
	a.thumbSeen = map[uint32]bool{1: true}
	apply()
	if a.thumbs[1] != nil {
		t.Fatal("thumbnail crossed connections")
	}
}

func TestPeekPreservesOnlyCopyUntilWindowCloses(t *testing.T) {
	p := &peekHost{}
	p.thumbs = map[uint32]*ui.Bitmap{1: {}}
	p.pruneThumbnails(protocol.StateSnapshot{
		Apps: []protocol.AppEntry{{Windows: []protocol.WindowInfo{{WindowID: 1, Minimized: true}}}},
	}, nil)
	if p.thumbs[1] == nil {
		t.Fatal("host may suppress an unchanged thumbnail on restore")
	}
	p.pruneThumbnails(protocol.StateSnapshot{}, nil)
	if len(p.thumbs) != 0 {
		t.Fatal("closed window retained in secondary preview")
	}
}

func TestHiddenWindowReleasesRecordBitmaps(t *testing.T) {
	a := &App{}
	a.records = newRecordStore(t.TempDir())
	defer a.records.flush()
	const host = "studio"
	data := paperJPEG()
	at := time.Now().Truncate(time.Second)
	a.writeRecord(host, recScreen, savedScreen{at, data})
	a.writeRecord(host, recWindows, savedWindows{Windows: []savedWindow{{ID: 42, Still: data}}})
	a.records.flush()
	screen := a.screenOf(host)
	saved := a.windowsOf(host)
	if screen == nil || saved == nil || saved.Windows[0].still() == nil {
		t.Fatal("missing preview fixture")
	}
	a.screenPeek = map[string]*ui.Bitmap{"studio.local": screen.bmp}
	a.lastWindows["missing"] = nil
	a.releaseHiddenBitmaps()
	if a.lastScreens[host] != nil || a.screenPeek["studio.local"] != nil || saved.Windows[0].bmp != nil {
		t.Fatal("decoded record previews survived hide")
	}
	if a.lastWindows[host] != saved || len(saved.Windows[0].Still) == 0 || saved.Windows[0].still() == nil {
		t.Fatal("cannot restore unchanged window from its compressed still")
	}
	if got := a.screenOf(host); got == nil || got.bmp == nil || !got.at.Equal(at) {
		t.Fatal("cannot reload saved screen after showing the window")
	}
}

func TestHiddenWindowKeepsLateJPEGWithoutPixels(t *testing.T) {
	a := &App{}
	a.records = newRecordStore(t.TempDir())
	defer a.records.flush()
	a.snapshot.Host.HostID = "studio"
	a.thumbSeen = map[uint32]bool{42: true}
	var apply func()
	a.onThumbnail(protocol.WindowThumbnail{WindowID: 42, JPEG: paperJPEG()}, func(f func()) { apply = f })
	if apply == nil {
		t.Fatal("no decoded thumbnail")
	}
	defer windowHidden.Store(windowHidden.Load())
	windowHidden.Store(true)
	a.releaseHiddenBitmaps()
	apply()
	if a.thumbs[42] != nil || len(a.stillJPEG[42]) == 0 {
		t.Fatal("late reply must retain only the compressed still")
	}
}
