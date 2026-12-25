package host_test

import (
	"fmt"
	"math"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

type cgPoint struct{ X, Y float64 }

// nudgeMouse moves the pointer as the Mac's own mouse would: past the host, which doesn't know of it.
func nudgeMouse(t *testing.T, x, y float64) {
	lib, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	var create func(source uintptr, kind uint32, at cgPoint, button uint32) uintptr
	var post func(tap uint32, event uintptr)
	purego.RegisterLibFunc(&create, lib, "CGEventCreateMouseEvent")
	purego.RegisterLibFunc(&post, lib, "CGEventPost")
	post(0, create(0, 5, cgPoint{x, y}, 0)) // kCGEventMouseMoved
}

// ANYREMOTE_LIVE_PHONE_DESK=<app name>, an app that won't go as narrow as a phone (UU远程), shows this
// Mac's desktop on a phone-shaped screen: scrolling sideways slides that app's window; the screen is
// still there, the window where it was slid to, a while after the stream; and it goes, with every
// window back in its place, once the Mac's own mouse moves. Nobody may touch the Mac meanwhile.
func TestPhoneDeskKeptLive(t *testing.T) {
	app := os.Getenv("ANYREMOTE_LIVE_PHONE_DESK")
	if app == "" {
		t.Skip("set ANYREMOTE_LIVE_PHONE_DESK to the name of an app too wide for a phone")
	}
	plat, err := platform.NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("permissions: %+v", plat.Permissions())
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "135790", Platform: plat})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	var shape, frames atomic.Uint64
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "135790", Store: store, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnVideoFrame: func(vf protocol.VideoFrame) {
			shape.Store(uint64(vf.Width)<<32 | uint64(vf.Height))
			frames.Add(1)
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	before, _ := plat.ListWindows()
	bounds := func(id uint32) (r protocol.Rect) {
		ws, _ := plat.ListWindows()
		for _, w := range ws {
			if w.WindowID == id {
				r = w.Bounds
			}
		}
		return r
	}
	var id uint32
	for _, w := range before {
		if w.AppName == app && w.Bounds.Width > 610 && w.Bounds.Height > 200 {
			id = w.WindowID
			break
		}
	}
	if id == 0 {
		for _, w := range before {
			t.Logf("%s %q %+v", w.AppName, w.Title, w.Bounds)
		}
		t.Fatalf("no wide window of %s", app)
	}
	desk := snap.Displays[0].DisplayID
	ready := plat.(platform.PhoneScreenReadier)
	start := func() time.Duration {
		began, n := time.Now(), frames.Load()
		if err := cli.StartWindowStreamEx(desk, 30, 1200, 80, false, false); err != nil {
			t.Fatal(err)
		}
		for s := shape.Load(); (frames.Load() == n || s>>32 >= s&0xffffffff) && time.Since(began) < 20*time.Second; s = shape.Load() {
			time.Sleep(10 * time.Millisecond)
		}
		return time.Since(began).Round(10 * time.Millisecond)
	}
	cli.SetStreamCodec("hevc")
	cli.SetDisplayFit(402, 708)
	t.Logf("first time: upright picture after %v", start())
	_ = plat.FocusWindow(id)
	time.Sleep(7 * time.Second)
	first, at := shape.Load(), bounds(id)
	t.Logf("picture %dx%d, %s at %+v", first>>32, first&0xffffffff, app, at)
	if at.Width <= 602 {
		t.Fatalf("%s went as narrow as the phone: choose another app", app)
	}
	swipe := func(dx float64) {
		for range 30 {
			_ = cli.SendInput(protocol.InputEvent{WindowID: desk, Kind: protocol.InputMouseScroll, RX: 0.5, RY: 0.5, DeltaX: dx})
			time.Sleep(16 * time.Millisecond)
		}
		time.Sleep(700 * time.Millisecond)
	}
	swipe(-3)
	some := bounds(id)
	swipe(-60)
	end := bounds(id)
	t.Logf("slid by a little: x %.0f, all the way: x %.0f", some.X, end.X)
	if some.X >= at.X-20 || math.Abs(end.X+end.Width-(at.X+600)) > 3 {
		t.Errorf("the window didn't slide to its other side: %+v, %+v, %+v", at, some, end)
	}
	_ = cli.StopWindowStream()
	time.Sleep(12 * time.Second) // it was once kept for 5
	if !ready.PhoneScreenReady(desk) {
		t.Fatal("the phone's screen didn't stay for coming back to")
	}
	t.Logf("coming back: upright picture after %v", start())
	time.Sleep(4 * time.Second)
	if s := shape.Load(); s != first {
		t.Errorf("the screen is another size on coming back: %dx%d", s>>32, s&0xffffffff)
	}
	if b := bounds(id); b != end {
		t.Errorf("%s moved while away: %+v, was %+v", app, b, end)
	}
	swipe(60)
	if b := bounds(id); math.Abs(b.X-at.X) > 3 {
		t.Errorf("the window didn't slide back: %+v", b)
	}
	_ = cli.StopWindowStream()
	time.Sleep(8 * time.Second)
	if !ready.PhoneScreenReady(desk) {
		t.Fatal("the phone's own last input counted as somebody using the Mac")
	}
	nudgeMouse(t, 200, 300)
	moved := time.Now()
	for ready.PhoneScreenReady(desk) && time.Since(moved) < 10*time.Second {
		time.Sleep(20 * time.Millisecond)
	}
	if ready.PhoneScreenReady(desk) {
		t.Error("the screen stayed though the Mac's mouse moved")
	}
	t.Logf("gone %v after the Mac's mouse moved", time.Since(moved).Round(10*time.Millisecond))
	time.Sleep(4 * time.Second)
	for _, w := range before {
		if b := bounds(w.WindowID); b.Width > 0 && math.Abs(b.X-w.Bounds.X)+math.Abs(b.Y-w.Bounds.Y)+math.Abs(b.Width-w.Bounds.Width)+math.Abs(b.Height-w.Bounds.Height) > 8 {
			t.Errorf("%s is at %+v, was at %+v", w.AppName, b, w.Bounds)
		}
	}
}
