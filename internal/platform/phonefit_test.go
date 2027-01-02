package platform

import (
	"testing"
	"time"
)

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

func TestClampMonitorOverhangAndTaskbarTrim(t *testing.T) {
	mon := fitRect{0, 0, 2560, 1440}
	// Minor 8px Win32 border overhang gets clamped into monitor bounds.
	clipped, ok := clampMonitorOverhang(fitRect{-8, -8, 516, 836}, mon, 16)
	if !ok || clipped != (fitRect{0, 0, 508, 828}) {
		t.Fatalf("expected minor overhang clamped, got ok=%v rect=%+v", ok, clipped)
	}
	// Multi-monitor straddling window (>16px outside) is not force-clamped.
	if _, ok := clampMonitorOverhang(fitRect{-120, 40, 500, 800}, mon, 16); ok {
		t.Fatal("expected straddling window not to be clamped")
	}

	// Bottom docked taskbar (96px at 200% 4K HiDPI) trims the bottom strip cleanly.
	win := fitRect{100, 500, 630, 1218}
	taskbarOverlap := win.overlap(fitRect{0, 1622, 3840, 96})
	trimmed, ok := trimTaskbarEdge(win, taskbarOverlap)
	if !ok || trimmed != (fitRect{100, 500, 630, 1122}) {
		t.Fatalf("expected bottom HiDPI taskbar strip trimmed, got ok=%v rect=%+v", ok, trimmed)
	}
	// Left docked taskbar (64px) trims the left strip cleanly.
	leftWin := fitRect{0, 100, 600, 800}
	leftOverlap := leftWin.overlap(fitRect{0, 0, 64, 1440})
	trimmedLeft, ok := trimTaskbarEdge(leftWin, leftOverlap)
	if !ok || trimmedLeft != (fitRect{64, 100, 536, 800}) {
		t.Fatalf("expected left taskbar strip trimmed, got ok=%v rect=%+v", ok, trimmedLeft)
	}
	// Covering popup overlapping the middle or >20% height is rejected.
	if _, ok := trimTaskbarEdge(fitRect{100, 100, 500, 200}, fitRect{100, 240, 500, 60}); ok {
		t.Fatal("expected >20% overlap not to be treated as minor taskbar strip")
	}
}

func TestPhoneFitBottomGap(t *testing.T) {
	start := time.Unix(10, 0)
	area := fitRect{-590, 30, 590, 970}
	short := fitRect{-590, 30, 590, 900}
	var r fitRetry
	r.begin(start)
	check := func(ms int, seen fitRect, want bool) {
		t.Helper()
		if got := r.bottomGap(start.Add(time.Duration(ms)*time.Millisecond), area, seen); got != want {
			t.Fatalf("at %d ms, seen %+v: retry = %v, want %v", ms, seen, got, want)
		}
	}
	check(200, short, false) // asynchronous resize still pending
	check(400, area, false)
	check(600, fitRect{-590, 30, 590, 968}, false) // border rounding
	check(600, fitRect{-590, 30, 480, 900}, false) // narrower
	check(600, fitRect{-590, 50, 590, 900}, false) // moved
	check(600, short, true)                        // app shrank back
	check(800, short, false)
	check(1600, short, true)
	check(3600, short, true)
	check(4800, short, false)           // app refuses to grow
	r.begin(start.Add(6 * time.Second)) // new work area
	check(6600, short, true)
	check(12000, short, false) // an unrelated resize later in the session
}
