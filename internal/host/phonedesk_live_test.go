package host_test

import (
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// ANYREMOTE_LIVE_PHONE_DESK=<app name>,<app name> shows this Mac's desktop on a phone-shaped screen
// for a few seconds, going from one of those apps to the other: after it settled, the screen must not
// change size again, coming back must find it still there, and once it is let go every window must be where it was. Its real screens go dark meanwhile.
func TestPhoneDeskStaysPutLive(t *testing.T) {
	first, second := os.Getenv("ANYREMOTE_LIVE_PHONE_DESK"), os.Getenv("ANYREMOTE_LIVE_PHONE_DESK_2")
	if first == "" || second == "" {
		t.Skip("set ANYREMOTE_LIVE_PHONE_DESK and ANYREMOTE_LIVE_PHONE_DESK_2 to two apps' names")
	}
	plat, err := platform.NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "135790", Platform: plat})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := plat.ListWindows()
	type size struct {
		w, h uint32
		at   time.Duration
	}
	sizes := make(chan size, 100)
	began := time.Now()
	var last size
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "135790", Store: store, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnVideoFrame: func(vf protocol.VideoFrame) {
			if vf.Width != last.w || vf.Height != last.h {
				last = size{vf.Width, vf.Height, time.Since(began).Round(time.Millisecond)}
				sizes <- last
			}
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	find := func(app string) uint32 {
		ws, _ := plat.ListWindows()
		for _, w := range ws {
			if w.AppName == app && w.Bounds.Width > 200 && w.Bounds.Height > 200 {
				return w.WindowID
			}
		}
		t.Fatalf("no window of %s", app)
		return 0
	}
	report := func(what string) (n int) {
		for {
			select {
			case s := <-sizes:
				n++
				t.Logf("%s: picture %dx%d at %v", what, s.w, s.h, s.at)
			default:
				return n
			}
		}
	}
	a, b := find(first), find(second)
	cli.SetStreamCodec("hevc")
	cli.SetDisplayFit(402, 708)
	began = time.Now()
	if err := cli.StartWindowStreamEx(snap.Displays[0].DisplayID, 30, 1200, 80, false, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(9 * time.Second)
	report("entering")
	ws, _ := plat.ListWindows()
	for _, w := range ws {
		if w.WindowID == a || w.WindowID == b {
			t.Logf("%s on the phone's screen: %.0fx%.0f", w.AppName, w.Bounds.Width, w.Bounds.Height)
		}
	}
	changes := 0
	for range 2 {
		for _, id := range []uint32{a, b} {
			_ = plat.FocusWindow(id)
			time.Sleep(1500 * time.Millisecond)
			changes += report("switching")
		}
	}
	_ = cli.StopWindowStream()
	time.Sleep(12 * time.Second) // longer than it once was kept; nobody may touch the Mac meanwhile
	if r, ok := plat.(platform.PhoneScreenReadier); !ok || !r.PhoneScreenReady(snap.Displays[0].DisplayID) {
		t.Error("the phone's screen didn't stay for coming back to")
	}
	began = time.Now()
	if err := cli.StartWindowStreamEx(snap.Displays[0].DisplayID, 30, 1200, 80, false, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	if n := report("coming back"); n > 0 {
		t.Errorf("the screen changed size %d times on coming back", n)
	}
	_ = cli.StopWindowStream()
	time.Sleep(time.Second)
	platform.SettleDisplays()
	var moved []string
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		after, _ := plat.ListWindows()
		at := map[uint32]protocol.Rect{}
		for _, w := range after {
			at[w.WindowID] = w.Bounds
		}
		moved = nil
		for _, w := range before {
			if r, ok := at[w.WindowID]; ok && (math.Abs(r.X-w.Bounds.X)+math.Abs(r.Y-w.Bounds.Y)+math.Abs(r.Width-w.Bounds.Width)+math.Abs(r.Height-w.Bounds.Height)) > 8 {
				moved = append(moved, fmt.Sprintf("%s is at %+v, was at %+v", w.AppName, r, w.Bounds))
			}
		}
		if len(moved) == 0 {
			break
		}
	}
	for _, m := range moved {
		t.Error(m)
	}
	if changes > 0 {
		t.Errorf("the screen changed size %d times while going between apps", changes)
	}
}
