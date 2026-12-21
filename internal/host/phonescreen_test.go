package host_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

const fakeDisplay = protocol.DisplayStreamFlag | 1

// fitProvider is a Mac with one display that records the streams asked of it and the shapes their
// virtual screens are given.
type fitProvider struct {
	mockLockableMacProvider
	mu     sync.Mutex
	starts []platform.StreamOptions
	fits   [][2]int
}

func (p *fitProvider) ListDisplays() ([]protocol.DisplayInfo, error) {
	return []protocol.DisplayInfo{{DisplayID: fakeDisplay, Name: "Fake", Main: true, Bounds: protocol.Rect{Width: 1920, Height: 1080}}}, nil
}

func (p *fitProvider) StartWindowStream(_ context.Context, opts platform.StreamOptions, _ func(platform.CapturedFrame)) (platform.StreamController, error) {
	p.mu.Lock()
	p.starts = append(p.starts, opts)
	p.mu.Unlock()
	return fitCtrl{p}, nil
}

type fitCtrl struct{ p *fitProvider }

func (fitCtrl) Update(platform.StreamOptions) {}
func (c fitCtrl) SetDisplayFit(w, h int, _ bool) {
	c.p.mu.Lock()
	c.p.fits = append(c.p.fits, [2]int{w, h})
	c.p.mu.Unlock()
}

func (p *fitProvider) wait(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		p.mu.Lock()
		ok := done()
		p.mu.Unlock()
		if ok {
			return
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	t.Fatalf("%s: starts %+v, fits %v", what, p.starts, p.fits)
}

// A phone that asks for a display shaped like its screen gets the host to show the display through
// a virtual screen of that shape, reshaped as the phone turns; a window's stream never is.
func TestDisplayStreamCarriesThePhonesShape(t *testing.T) {
	plat := &fitProvider{}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: plat})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	cli.SetDisplayFit(393, 852)
	if err := cli.StartWindowStreamEx(fakeDisplay, 30, 1200, 80, false, false); err != nil {
		t.Fatal(err)
	}
	plat.wait(t, "display stream with the phone's shape", func() bool {
		return len(plat.starts) == 1 && plat.starts[0].FitWidth == 393 && plat.starts[0].FitHeight == 852
	})

	cli.SetDisplayFit(852, 393) // turned
	if err := cli.UpdateWindowStreamEx(fakeDisplay, 30, 1200, 80, false, false); err != nil {
		t.Fatal(err)
	}
	plat.wait(t, "reshaped when the phone turned", func() bool {
		return len(plat.fits) == 1 && plat.fits[0] == [2]int{852, 393}
	})

	if err := cli.StartWindowStreamEx(7, 30, 1200, 80, false, false); err != nil { // a window
		t.Fatal(err)
	}
	plat.wait(t, "a window's stream has no shape", func() bool {
		return len(plat.starts) == 2 && plat.starts[1].WindowID == 7 && plat.starts[1].FitWidth == 0
	})

	cli.SetDisplayFit(0, 0) // the phone stopped asking: the display as it is
	if err := cli.StartWindowStreamEx(fakeDisplay, 30, 1200, 80, false, false); err != nil {
		t.Fatal(err)
	}
	plat.wait(t, "the display as it is", func() bool {
		return len(plat.starts) == 3 && plat.starts[2].FitWidth == 0 && plat.starts[2].FitHeight == 0
	})
}
