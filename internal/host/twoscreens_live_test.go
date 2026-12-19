package host

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// twoScreens reports the Mac's main display twice, the second as 「测试副屏」 with an ID of its
// own, and streams the main display for it: a stand-in for a second monitor.
type twoScreens struct {
	platform.Provider
	mainID, fakeID uint32
}

func (t *twoScreens) ListDisplays() ([]protocol.DisplayInfo, error) {
	ds, err := t.Provider.(platform.DisplayLister).ListDisplays()
	if err != nil || len(ds) == 0 {
		return ds, err
	}
	main := ds[0]
	t.mainID = main.DisplayID
	fake := main
	fake.DisplayID, fake.Name, fake.Main = protocol.DisplayStreamFlag|0x7e57, "测试副屏", false
	fake.Bounds.X += main.Bounds.Width
	t.fakeID = fake.DisplayID
	return []protocol.DisplayInfo{main, fake}, nil
}

func (t *twoScreens) StartWindowStream(ctx context.Context, opts platform.StreamOptions, onFrame func(platform.CapturedFrame)) (platform.StreamController, error) {
	if opts.WindowID == t.fakeID {
		opts.WindowID = t.mainID
		return t.Provider.StartWindowStream(ctx, opts, func(cf platform.CapturedFrame) {
			cf.WindowID = t.fakeID
			onFrame(cf)
		})
	}
	return t.Provider.StartWindowStream(ctx, opts, onFrame)
}

// TestTwoScreensHost runs a host with two screens for trying display switching from a phone:
// ANYREMOTE_TWO_SCREENS=<config dir> go test -run TwoScreensHost -timeout 0 ./internal/host
func TestTwoScreensHost(t *testing.T) {
	dir := os.Getenv("ANYREMOTE_TWO_SCREENS")
	if dir == "" {
		t.Skip("set ANYREMOTE_TWO_SCREENS")
	}
	base, err := platform.NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(Config{ListenAddr: "0.0.0.0:7899", ConfigDir: dir, Platform: &twoScreens{Provider: base}})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	time.Sleep(10 * time.Minute)
}

// Switching the whole desktop from one screen to another: the second screen's picture comes,
// tagged with its own ID, and the first one's stops. Needs screen recording:
// ANYREMOTE_LIVE_SCREENS=1 go test -run SwitchScreens ./internal/host
func TestSwitchScreensLive(t *testing.T) {
	if os.Getenv("ANYREMOTE_LIVE_SCREENS") == "" {
		t.Skip("set ANYREMOTE_LIVE_SCREENS=1")
	}
	base, err := platform.NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	two := &twoScreens{Provider: base}
	srv, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "135792", Platform: two})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	phone, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	var mu sync.Mutex
	count := map[uint32]int{}
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: srv.ln.Addr().String(), PIN: "135792", Store: phone, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnVideoFrame: func(vf protocol.VideoFrame) {
			mu.Lock()
			count[vf.WindowID]++
			mu.Unlock()
		}}})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	if len(snap.Displays) != 2 {
		t.Fatalf("displays: %+v", snap.Displays)
	}
	a, b := snap.Displays[0].DisplayID, snap.Displays[1].DisplayID
	for _, id := range []uint32{a, b, a} {
		if err := cli.StartWindowStream(id, 15, 800, 60, false); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2500 * time.Millisecond)
		mu.Lock()
		got, other := count[id], count[a^b^id]
		for k := range count {
			count[k] = 0
		}
		mu.Unlock()
		t.Logf("screen %x: %d pictures, other screen %d", id, got, other)
		if got < 3 {
			t.Fatalf("screen %x sent only %d pictures", id, got)
		}
		if other > 2 { // a picture already on its way may still land
			t.Fatalf("the other screen kept sending: %d", other)
		}
	}
}
