package uiapp

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
)

// The capsule names the device that watches this computer, from when it does until it stops: not one
// that is only connected, nor with the setting off.
func TestControlledCapsule(t *testing.T) {
	a, srv, _ := macApp(t)
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	store.SetDeviceName("我的 iPhone")
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	wait := func(want string) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); a.controlledText() != want; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("says %q, want %q", a.controlledText(), want)
			}
		}
	}
	wait("") // connected, watching nothing
	var win uint32
	for _, app := range snap.Apps {
		for _, w := range app.Windows {
			win = w.WindowID
		}
	}
	if win == 0 {
		t.Fatal("no window to watch")
	}
	if err := cli.StartWindowStream(win, 10, 640, 50, false); err != nil {
		t.Fatal(err)
	}
	wait("我的 iPhone 正在控制这台电脑")

	if err := cli.StopWindowStream(); err != nil {
		t.Fatal(err)
	}
	wait("")
	if err := cli.StartWindowStream(win, 10, 640, 50, false); err != nil {
		t.Fatal(err)
	}
	wait("我的 iPhone 正在控制这台电脑")

	a.settings.ControlledNoticeOff = true
	wait("")
	a.settings.ControlledNoticeOff = false
	wait("我的 iPhone 正在控制这台电脑")

	srv.DisconnectClient(srv.ActiveClients()[0].DeviceID)
	wait("")
}

// The capsule is in the corner above the taskbar or Dock, and as wide as its text, whose length in a
// device's name is limited.
func TestControlledCapsuleFits(t *testing.T) {
	at := controlledPlace(mygo.Rectangle{X: 100, Y: 25, Width: 1440, Height: 800}, 300, nil)
	if at.X+300 != 1540-controlledMargin || at.Y+controlledH != 825-controlledMargin {
		t.Fatalf("at %v", at)
	}
	a := newTestApp(t)
	for i, s := range []string{"我的 iPhone 正在控制这台电脑", "一台名字特别长长长长长长长长长… 等 12 台设备正在控制这台电脑"} {
		a.controlled.text, a.controlled.w = s, 0
		w := controlledGuess(s)
		tt := ui.NewTesterWith(a.viewControlled, w, controlledH, ui.TesterOptions{})
		tt.SetScale(2)
		if !tt.HasText(s) {
			t.Fatalf("texts: %v", tt.Texts())
		}
		if dir := os.Getenv("ANYREMOTE_SNAP_DIR"); dir != "" {
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("controlled_%d.png", i)))
			if err != nil {
				t.Fatal(err)
			}
			_ = png.Encode(f, tt.Image())
			_ = f.Close()
		}
	}
}

// Where the capsule is dragged to is kept: by the same edge or in the middle with another width, on
// its own screen while there is one, and always on a screen.
func TestControlledCapsuleSpot(t *testing.T) {
	first := mygo.Display{Bounds: mygo.Rectangle{Width: 1440, Height: 900}, WorkArea: mygo.Rectangle{Y: 25, Width: 1440, Height: 800}, Primary: true}
	second := mygo.Display{Bounds: mygo.Rectangle{X: 1440, Width: 1920, Height: 1080}, WorkArea: mygo.Rectangle{X: 1440, Width: 1920, Height: 1080}}
	both := []mygo.Display{second, first}
	put := func(ds []mygo.Display, w int, s *ControlledSpot) mygo.Rectangle {
		return controlledPlace(controlledArea(ds, s.X, s.Y), w, s)
	}

	mid := mygo.Rectangle{X: 1440 + (1920-300)/2, Y: controlledMargin, Width: 300, Height: controlledH} // top middle of the second
	s := controlledSpot(second.WorkArea, mid)
	if got := put(both, 300, s); got != mid {
		t.Errorf("back at %v, want %v", got, mid)
	}
	if got := put(both, 200, s); got.X != 1440+(1920-200)/2 || got.Y != mid.Y {
		t.Errorf("a narrower one at %v", got)
	}
	if got := put([]mygo.Display{first}, 300, s); got.X != (1440-300)/2 || got.Y != 25+controlledMargin {
		t.Errorf("without its screen at %v", got)
	}
	off := controlledSpot(first.WorkArea, mygo.Rectangle{X: -100, Y: 850, Width: 300, Height: controlledH}) // half off the screen
	if got := put(both, 300, off); got.X != controlledMargin || got.Y != 825-controlledH-controlledMargin {
		t.Errorf("dropped off the edge, at %v", got)
	}
}

// The capsule takes the mouse only from this computer's own: a device can't see it.
func TestControlledCapsuleHold(t *testing.T) {
	now := time.Now()
	box := mygo.Rectangle{X: 100, Y: 100, Width: 200, Height: controlledH}
	in, in2, out := mygo.Point{X: 150, Y: 110}, mygo.Point{X: 160, Y: 110}, mygo.Point{X: 10, Y: 10}
	var h controlledHold
	step := func(p mygo.Point, remote time.Time, on, dropped bool) {
		t.Helper()
		now = now.Add(controlledTick)
		if d := h.step(now, p, box, remote); h.on != on || d != dropped {
			t.Fatalf("on %v, dropped %v; want %v, %v", h.on, d, on, dropped)
		}
	}
	var never time.Time
	step(in, never, false, false) // nobody knows yet who left it there
	step(out, never, false, false)
	step(in, never, true, false)
	step(in, now, false, false) // a device's click there goes through
	last := now
	step(in2, last, false, false) // the device moves it
	now = now.Add(time.Minute)
	step(in2, last, false, false) // still where the device left it
	step(in, last, true, false)

	step(mygo.Point{X: 500, Y: 110}, last, true, false) // dragged, with the mouse ahead of it
	box.X += 50
	step(mygo.Point{X: 500, Y: 110}, last, true, false)
	step(mygo.Point{X: 500, Y: 110}, last, true, false)
	now = now.Add(controlledRest)
	step(mygo.Point{X: 200, Y: 110}, last, true, true)
	step(mygo.Point{X: 200, Y: 110}, last, true, false)
	step(out, last, true, false)
	now = now.Add(controlledRest)
	step(out, last, false, false)

	step(mygo.Point{X: 200, Y: 110}, last, true, false)
	box.X += 50
	step(mygo.Point{X: 210, Y: 110}, last, true, false)
	step(mygo.Point{X: 210, Y: 110}, now, false, true) // a device takes the mouse in the middle of a drag
}
