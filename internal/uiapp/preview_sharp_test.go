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

// sizedComputer has one screen, and its stills are as wide as asked for, with one-pixel detail that
// makes them as heavy as a screen full of text.
type sizedComputer struct{ *fakeComputer }

func (s *sizedComputer) ListDisplays() ([]protocol.DisplayInfo, error) {
	return []protocol.DisplayInfo{{DisplayID: protocol.DisplayStreamFlag | 1, Name: "Main", Main: true,
		Bounds: protocol.Rect{Width: 1600, Height: 1000}}}, nil
}

func (s *sizedComputer) WindowThumbnail(_ uint32, maxWidth int) ([]byte, int, int, error) {
	w, h := maxWidth, maxWidth*10/16
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetGray(x, y, color.Gray{Y: uint8(80 + (x*7+y*13)%5*30)})
		}
	}
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 72})
	return buf.Bytes(), w, h, err
}

// TestPreviewIsNotStretched: the still on a computer's page has a pixel for every pixel it is drawn
// on, also once the window has grown.
func TestPreviewIsNotStretched(t *testing.T) {
	mac := &sizedComputer{newFakeComputer(color.RGBA{40, 90, 160, 255})}
	srv, ep := startFakeHost(t, mac)
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	tt := ui.NewTesterWith(app.View, 1280, 820, ui.TesterOptions{Dark: true})
	trustOn(t, app, ep, "886644")
	app.connectToEndpoint(ep)
	h := protocol.HostInfo{HostID: srv.HostInfo().HostID, Hostname: "Studio", HasGUI: true}
	for _, size := range [][2]int{{1280, 820}, {1500, 960}} {
		tt.SetSize(size[0], size[1])
		var drawn, got float32
		if !pump(t, tt, 6*time.Second, func() bool {
			app.discovered = []discovery.DiscoveredHost{{Host: h, Endpoint: ep, Source: "tailscale", LastSeen: time.Now().Add(time.Hour)}}
			app.page = navDevices
			stage, ok := tt.Find("屏幕预览")
			bmp := app.screenPeek[ep]
			if !ok || bmp == nil {
				return false
			}
			w, _ := bmp.Size()
			drawn, got = stage.W*float32(app.localDisplayScale()), float32(w)
			return drawn > maxOldStill && got >= drawn-2 // the stage's border isn't picture
		}) {
			t.Fatalf("%v: a %v px still is drawn %v px wide", size, got, drawn)
		}
		t.Logf("%v: %v px still drawn %v px wide", size, got, drawn)
	}
}

const maxOldStill = 960 // what every preview used to get at most

// TestPreviewClickEntersDesktop: a click anywhere on the preview enters the desktop, once, with a
// picture on it or not; so does its button.
func TestPreviewClickEntersDesktop(t *testing.T) {
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	const w, h = 734, 458
	for _, screen := range []*ui.Bitmap{nil, ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2*w, 2*h)))} {
		entered := 0
		tt := ui.NewTesterWith(func(c *ui.Context) {
			app.renderDesktopPreviewStage(c, sideDevice{}, screen, w, h, false, false, false, func(bool) { entered++ })
		}, 800, 600, ui.TesterOptions{Dark: true})
		tt.Frame()
		if r, ok := tt.Find("进入桌面"); !ok || r.X < w/2 || r.X+r.W > w-10 || r.Y < h/2 || r.Y+r.H > h-10 {
			t.Errorf("picture %v: 进入桌面 at %v (%v), want it in the picture's bottom right corner", screen != nil, r, ok)
		}
		for i, at := range [][2]float32{{200, 150}, {w - 20, h - 20}, {w - 40, h - 14 - previewActionH/2}} {
			tt.ClickAt(at[0], at[1])
			tt.Frame()
			if entered != i+1 {
				t.Fatalf("picture %v: entered %d times after a click at %v, want %d", screen != nil, entered, at, i+1)
			}
		}
	}
}

func TestEmptyPreview(t *testing.T) {
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	defer english.Store(false)
	for _, en := range []bool{false, true} {
		english.Store(en)
		const w, h = 1004, 628
		connected, connecting := false, false
		tt := ui.NewTesterWith(func(c *ui.Context) {
			app.renderDesktopPreviewStage(c, sideDevice{name: "Studio"}, nil, w, h, connected, connecting, false, func(bool) {})
		}, w, h, ui.TesterOptions{Dark: en})
		tt.SetScale(2)
		tt.Frame()
		tt.Move(w/4, h/3)
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
		img := tt.Image()
		x, y := img.Bounds().Dx()/4, img.Bounds().Dy()/3
		if left, right := img.At(x, y), img.At(3*x, y); left != right {
			t.Fatalf("uneven preview on hover: %v vs %v", left, right)
		}
		r, ok := tt.Find("Studio")
		if !ok || r.X+r.W/2 < w/2-2 || r.X+r.W/2 > w/2+2 || !tt.HasText(tr("连接后可查看桌面")) {
			t.Fatalf("placeholder %v: %v", r, tt.Texts())
		}
		if en {
			saveSnap(t, tt, "empty_en.png")
		} else {
			saveSnap(t, tt, "empty_zh.png")
		}
		connecting = true
		tt.Frame()
		if tt.HasText(tr("连接后可查看桌面")) {
			t.Fatal("still disconnected")
		}
		connected, connecting = true, false
		tt.Frame()
		if !tt.HasText(tr("正在等待桌面画面…")) {
			t.Fatal(tt.Texts())
		}
	}
}
