package platform

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"anyremote/internal/protocol"
)

func TestReadableScale(t *testing.T) {
	for short, want := range map[int]int{2160: 350, 1440: 225, 1200: 200, 1080: 175, 768: 125, 500: 100} {
		if got := winScales[readableScale(short, phoneScreenShort)]; got != want {
			t.Errorf("%d pixels across: %d %%, want %d", short, got, want)
		}
	}
}

// An upright phone has the whole display stand upright, all of it in the picture, and everything is as
// before once the phone left. It blanks the display, so only when asked for.
func TestDisplayFollowsPhone(t *testing.T) {
	if os.Getenv("ANYREMOTE_TURN") == "" {
		t.Skip("set ANYREMOTE_TURN: it turns this computer's display")
	}
	p, _ := NewProvider()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer SettleDisplays()
	now := func() (fitRect, scaleInfo, uint32) {
		m := rawMonitors()[0]
		s, ok := scaleOf(m.devName)
		mode, _ := currentMode(m.devName)
		t.Logf("%v, turn %d, scale %v %d (%d to %d)", toFit(m.rect), mode[modeTurn], ok, s.now, s.min, s.max)
		return toFit(m.rect), s, mode[modeTurn]
	}
	was, wasScale, wasTurn := now()
	if !wasScale.set(wasScale.now) {
		t.Error("Windows doesn't take a scale")
	}
	const overlapped = 0xCF0000
	win := testWindow(t, "turn", 0, overlapped, fitRect{was.x + 60, was.y + 40, 420, 300})
	place := func() (w winPlacement) {
		w.Length = uint32(unsafe.Sizeof(w))
		pGetWindowPlacement.Call(uintptr(win), uintptr(unsafe.Pointer(&w)))
		return w
	}
	wasPlace := place()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	frames := make(chan CapturedFrame, 1000)
	at := time.Now()
	ctrl, err := p.StartWindowStream(ctx, StreamOptions{WindowID: winDisplayID, MaxFPS: 30, MaxWidth: 2880, Quality: 84, Codec: protocol.CodecHEVC, FitWidth: 390, FitHeight: 700},
		func(cf CapturedFrame) { frames <- cf })
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("started after %v", time.Since(at).Round(time.Millisecond))
	// The picture there is a moment later, when all has settled.
	latest := func() (cf CapturedFrame) {
		pump(3 * time.Second)
		for {
			select {
			case cf = <-frames:
			default:
				return cf
			}
		}
	}
	check := func(what string, upright bool) {
		t.Helper()
		cf := latest()
		r, _, _ := now()
		_, seen, _ := frameOf(win)
		t.Logf("%s: a picture of %d×%d made by %+v, the window at %v", what, cf.Width, cf.Height, cf.Made, seen)
		if r.h > r.w != upright || cf.Height > cf.Width != upright {
			t.Errorf("%s: a picture of %d×%d of a display of %d×%d", what, cf.Width, cf.Height, r.w, r.h)
		}
		if a, b := float64(cf.Width)*float64(r.h), float64(cf.Height)*float64(r.w); a < b*0.98 || a > b*1.02 {
			t.Errorf("%s: not all of the display", what)
		}
		if seen.w < r.w*9/10 || !r.contains(seen) {
			t.Errorf("%s: the window doesn't fill it", what)
		}
	}
	check("upright", true)
	t.Run("picture", TestScreenView) // what the card gives is what a screenshot shows
	ctrl.(DisplayFitter).SetDisplayFit(700, 390, false)
	check("lying", false)
	ctrl.(DisplayFitter).SetDisplayFit(390, 700, false)
	check("upright again", true)
	cancel()
	pump(2 * time.Second)
	if r, _, _ := now(); r.h < r.w {
		t.Error("it went back at once: the phone may only be on its way elsewhere")
	}
	SettleDisplays()
	pump(2 * time.Second)
	r, s, turn := now()
	if r != was || s.now != wasScale.now || turn != wasTurn {
		t.Errorf("not as before: %v, was %v", r, was)
	}
	if got := place(); got.Normal != wasPlace.Normal || got.ShowCmd != wasPlace.ShowCmd {
		t.Errorf("the window is at %v, was at %v", got.Normal, wasPlace.Normal)
	}
	if _, err := os.Stat(turnedNote()); err == nil {
		t.Error("the note is still there")
	}

	// One that ended all at once left it turned: the next start puts it back.
	left := turnedScreen{Dev: rawMonitors()[0].devName}
	if err := left.shape(was, was.w >= was.h, phoneScreenShort); err != nil {
		t.Fatal(err)
	}
	pump(2 * time.Second)
	now()
	_, _ = NewProvider()
	pump(2 * time.Second)
	if r, s, _ := now(); r != was || s.now != wasScale.now {
		t.Errorf("left turned: %v, was %v", r, was)
	}
}
