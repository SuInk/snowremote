package platform

import "testing"

func TestPhoneRegion(t *testing.T) {
	big := fitRect{0, 0, 2560, 1440}
	// Upright: the display's whole height, in the middle, the phone's shape.
	r := phoneRegion(big, 390, 760)
	if r.h != 1440 || r.w != 738 || r.x != 911 || r.y != 0 {
		t.Fatalf("upright: %+v", r)
	}
	// On its side: as wide as goes, down to the taskbar.
	r = phoneRegion(fitRect{100, 50, 1920, 1200}, 800, 390)
	if r.x != 100 || r.w != 1920 || r.bottom() != 1250 || r.h != 936 {
		t.Fatalf("on its side: %+v", r)
	}
	if phoneRegion(big, 0, 760) != big {
		t.Fatal("no shape: the display itself")
	}
}

func TestWiderRegion(t *testing.T) {
	display := fitRect{-1920, 0, 1920, 1080}
	base := phoneRegion(display, 390, 760)
	if got := widerRegion(base, display, fitRect{base.x, 0, base.w - 10, 900}); got != base {
		t.Fatalf("one that fits changes it: %+v", got)
	}
	// One that won't go narrower: as wide as it, still in the middle.
	got := widerRegion(base, display, fitRect{-900, 0, 900, 700})
	if got.w != 900 || got.x != -1410 || got.h != 1080 {
		t.Fatalf("%+v", got)
	}
	if got = widerRegion(base, display, fitRect{-3000, 0, 3000, 700}); got != display {
		t.Fatalf("never more than the display: %+v", got)
	}
	// The window is then moved into it.
	if w := putInto(fitRect{-1410, 0, 900, 1040}, fitRect{-300, 600, 900, 700}); w != (fitRect{-1410, 340, 900, 700}) {
		t.Fatalf("%+v", w)
	}
}
