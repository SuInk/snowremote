package uiapp

import (
	"image"
	"math"
	"testing"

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
	a.peekLocked = map[string]bool{ep: true}
	a.wallpapers = map[string]*ui.Bitmap{"studio": ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 320, 180)))}
	a.settings.HomeChatWidth = 240
	tt := ui.NewTester(a.View, 1292, 760)
	defer english.Store(english.Load())
	for _, tc := range []struct {
		lang, label string
		aspect      float32
	}{{"zh", "桌面壁纸", 1.414}, {"en", "Desktop picture", 1.6}} {
		setShownLanguage(tc.lang)
		a.peekAspect = map[string]float32{ep: tc.aspect}
		for _, width := range []int{1292, 1050} {
			tt.SetSize(width, 760)
			for range 3 {
				tt.Frame()
			}
			r, ok := tt.Find(tc.label)
			if !ok || math.Abs(float64(r.W-r.H*16/9)) > 2 {
				t.Fatalf("locked preview at width %d: %v, expected a 16:9 wallpaper", width, r)
			}
		}
		a.peekLocked[ep] = false
		if got := a.homePreviewAspect(a.chosenDevice(), false, a.wallpapers["studio"]); got != tc.aspect {
			t.Fatalf("unlocked preview aspect %v, want %v", got, tc.aspect)
		}
		a.peekLocked[ep] = true
	}
}
