package uiapp

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPairingCompact(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			a := newTestApp(t)
			defer english.Store(english.Swap(lang == "en"))
			a.simulateMobile = false
			a.settings.AccountService = "http://127.0.0.1:1"
			a.page, a.deviceSel = navDevices, "all"
			tt := ui.NewTester(a.View, 1120, 760)
			widths := make(map[string]float32)
			for _, size := range [][2]int{{1120, 760}, {768, 480}, {720, 390}, {800, 512}, {1024, 600}} {
				w, h := size[0], size[1]
				tt.SetSize(w, h)
				for range 3 {
					tt.Frame()
				}
				var previous ui.Rect
				for _, action := range []string{"登录 SnowRemote", "查找附近的电脑", "打开官网"} {
					r, ok := tt.Find(tr(action))
					if r.Y < previous.Y+previous.H && r.X < previous.X+previous.W {
						t.Errorf("%dx%d: %q overlaps previous button: %+v, %+v", w, h, tr(action), previous, r)
					}
					previous = r
					if w == 1120 {
						widths[action] = r.W
					}
					if r.W+1 < widths[action] {
						t.Errorf("%dx%d: %q clipped to %.1f, needs %.1f", w, h, tr(action), r.W, widths[action])
					}
					if !ok || r.X < a.sideWidth(float32(w)) || r.Y < 0 || r.X+r.W > float32(w)-16 || r.Y+r.H > float32(h) {
						t.Errorf("%dx%d: %q outside main area: %+v", w, h, tr(action), r)
					}
				}
			}
			tt.SetSize(720, 390)
			tt.Frame()
			if err := tt.Click(tr("查找附近的电脑")); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.addOpen {
				t.Error("discovery did not open in the compact layout")
			}
		})
	}
}
