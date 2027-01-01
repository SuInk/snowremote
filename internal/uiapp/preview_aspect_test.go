package uiapp

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
)

func TestLockedPreviewAspect(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	const ep = "192.0.2.1:7890"
	a.discovered = []discovery.DiscoveredHost{{Host: protocol.HostInfo{HostID: "studio", Hostname: "Studio", HasGUI: true}, Endpoint: ep}}
	a.page, a.deviceSel = navDevices, "pc:studio"
	a.remotePeekAt = map[string]remotePreview{ep: {host: "studio", started: time.Now(), lockedAt: time.Now()}}
	a.wallpapers = map[string]*ui.Bitmap{"studio": ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 320, 180)))}
	a.settings.HomeChatWidth = 240
	tt := ui.NewTester(a.View, 1292, 760)
	defer english.Store(english.Load())
	for _, tc := range []struct {
		lang, label string
		aspect      float32
	}{{"zh", "桌面壁纸", 1.414}, {"en", "Desktop wallpaper", 1.6}, {"zh", "桌面壁纸", 9.0 / 16}, {"en", "Desktop wallpaper", 32.0 / 9}} {
		setShownLanguage(tc.lang)
		a.peekAspect = map[string]float32{ep: tc.aspect}
		for _, width := range []int{1292, 1050} {
			tt.SetSize(width, 760)
			for range 3 {
				tt.Frame()
			}
			tt.Advance(time.Second)
			tt.Frame()
			r, ok := tt.Find(tc.label)
			// The image sits inside the half-point border on all four sides.
			if !ok || math.Abs(float64((r.W+1)-(r.H+1)*tc.aspect)) > 2 {
				t.Fatalf("locked preview at width %d: %v, expected display ratio %v", width, r, tc.aspect)
			}
		}
		delete(a.remotePeekAt, ep)
		if got := a.homePreviewAspect(a.chosenDevice(), false, a.wallpapers["studio"]); got != tc.aspect {
			t.Fatalf("unlocked preview aspect %v, want %v", got, tc.aspect)
		}
		a.remotePeekAt[ep] = remotePreview{host: "studio", started: time.Now(), lockedAt: time.Now()}
	}

	a.peekAspect = nil
	d := a.chosenDevice()
	if got := a.homePreviewAspect(d, false, nil); got != float32(16.0/9) {
		t.Fatalf("no display metadata: got %v", got)
	}
	a.snapshot.Displays = []protocol.DisplayInfo{{Main: true, Bounds: protocol.Rect{Width: 1600, Height: 1200}}}
	a.peekAspect = map[string]float32{ep: 1.6}
	if got := a.homePreviewAspect(d, true, nil); got != float32(4.0/3) {
		t.Fatalf("connected display: got %v", got)
	}
}
