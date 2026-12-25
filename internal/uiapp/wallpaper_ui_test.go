package uiapp

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
)

// paperJPEG is a desktop picture, told from a fake computer's screen by its size.
func paperJPEG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 480, 300))
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:], []byte{40, 60, byte(120 + i/4/480/3), 255})
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, nil)
	return buf.Bytes()
}

func whichPicture(b *ui.Bitmap) string {
	if b == nil {
		return "nothing"
	}
	if w, _ := b.Size(); w == 480 {
		return "the desktop picture"
	}
	return "the screen"
}

// papered is a computer whose desktop picture isn't what its screen shows.
type papered struct {
	*fakeComputer
	paper []byte
}

func (p *papered) ListDisplays() ([]protocol.DisplayInfo, error) {
	return []protocol.DisplayInfo{{DisplayID: protocol.DisplayStreamFlag | 1, Name: "Main", Main: true,
		Bounds: protocol.Rect{Width: 1600, Height: 1000}}}, nil
}

func (p *papered) WindowThumbnail(id uint32, w int) ([]byte, int, int, error) {
	if id == protocol.WallpaperStillID {
		return p.paper, 480, 300, nil
	}
	return p.fakeComputer.WindowThumbnail(id, w)
}

// TestPreviewIsWallpaperUntilConnected: a computer's page shows its desktop picture, its screen once
// connected, and the desktop picture again after, also in the next run and when it is away.
func TestPreviewIsWallpaperUntilConnected(t *testing.T) {
	mac := &papered{newFakeComputer(color.RGBA{200, 40, 40, 255}), paperJPEG()}
	srv, ep := startFakeHost(t, mac)
	dir := t.TempDir()
	app, err := New(Options{ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	app.records = newRecordStore(dir)
	tt := ui.NewTesterWith(app.View, 1280, 820, ui.TesterOptions{Dark: true})
	trustOn(t, app, ep, "886644")
	h := protocol.HostInfo{HostID: srv.HostInfo().HostID, Hostname: "Studio", HasGUI: true}
	pc := sideComputer{id: h.HostID, ep: ep}
	shows := func(when, want string) {
		t.Helper()
		var got string
		if !pump(t, tt, 6*time.Second, func() bool {
			app.discovered = []discovery.DiscoveredHost{{Host: h, Endpoint: ep, Source: "tailscale", LastSeen: time.Now().Add(time.Hour)}}
			app.page, app.deviceSel = navDevices, "pc:"+h.HostID
			_, drawn := tt.Find("屏幕预览")
			got = whichPicture(app.previewOf(pc))
			return drawn && got == want
		}) {
			t.Fatalf("%s the page shows %q, want %q", when, got, want)
		}
		saveSnap(t, tt, "wallpaper-"+when+".png")
	}
	const paper, screen = "the desktop picture", "the screen"
	shows("before", paper)
	app.connectToEndpoint(ep)
	shows("connected", screen)
	app.disconnectRemote()
	shows("after", paper)

	app.wallpapers = nil // the next run
	if got := whichPicture(app.wallpaperOf(h.HostID)); got != paper {
		t.Errorf("kept %q, want the desktop picture", got)
	}
	app.clearRecords(h.HostID)
	if app.wallpaperOf(h.HostID) != nil {
		t.Error("清除记录 left the desktop picture")
	}
}

// TestAwayComputerShowsWallpaper: so does the page of a computer that is away.
func TestAwayComputerShowsWallpaper(t *testing.T) {
	a, tt := deskWithAway(t, true)
	if _, ok := tt.Find("上次的画面"); !ok {
		t.Fatal("with no desktop picture, its last screen should show")
	}
	a.writeRecord("imac", recWallpaper, savedWallpaper{paperJPEG()})
	a.wallpapers = nil
	for range 3 {
		tt.Frame()
	}
	if _, ok := tt.Find("桌面壁纸"); !ok {
		t.Error("its desktop picture doesn't show")
	}
	if _, ok := tt.Find("上次的画面"); ok {
		t.Error("its last screen still shows")
	}
	saveSnap(t, tt, "wallpaper-away.png")
}
