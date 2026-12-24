package host_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// slowProvider takes its time to start a stream, as a Mac making a virtual screen does.
type slowProvider struct {
	fitProvider
	gate chan struct{}
}

func (p *slowProvider) StartWindowStream(ctx context.Context, opts platform.StreamOptions, f func(platform.CapturedFrame)) (platform.StreamController, error) {
	c, err := p.fitProvider.StartWindowStream(ctx, opts, f)
	<-p.gate
	return c, err
}

// While a stream is starting the connection still answers, and of the requests that came meanwhile
// only the last start is made.
func TestSlowStreamStartHoldsUpNothing(t *testing.T) {
	plat := &slowProvider{gate: make(chan struct{})}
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

	start := func(w int) {
		cli.SetDisplayFit(w, 852)
		if err := cli.StartWindowStreamEx(fakeDisplay, 30, 1200, 80, false, false); err != nil {
			t.Fatal(err)
		}
	}
	start(301)
	plat.wait(t, "the first start", func() bool { return len(plat.starts) == 1 })
	start(302)
	start(303)
	// A stream that takes longer than the device waits for an answer (8 s) must not lose it.
	time.Sleep(9 * time.Second)
	if err := cli.RefreshState(); err != nil {
		t.Fatalf("the connection was lost while a stream started: %v", err)
	}
	close(plat.gate)
	plat.wait(t, "only the last of the starts that waited", func() bool {
		return len(plat.starts) == 2 && plat.starts[1].FitWidth == 303
	})
}

// sizingProvider has a window, 7, that can't be sized until its stream has brought it here.
type sizingProvider struct {
	slowProvider
	sizes []string
}

func (p *sizingProvider) ListWindows() ([]protocol.WindowInfo, error) {
	return []protocol.WindowInfo{{WindowID: 7, AppName: "Notes", Bounds: protocol.Rect{X: 10, Y: 20, Width: 1300, Height: 800}}}, nil
}

func (p *sizingProvider) ResizeWindow(id uint32, w, h float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sizes = append(p.sizes, fmt.Sprintf("%d %.0fx%.0f", id, w, h))
	return nil
}

func (p *sizingProvider) sized() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.sizes)
}

// A window is sized once its stream has started, which brings it from another desktop or out of the
// Dock; and one the device has left meanwhile isn't sized any more.
func TestWindowSizedOnceItsStreamStarted(t *testing.T) {
	for _, leaves := range []bool{false, true} {
		t.Run(fmt.Sprintf("leaves=%v", leaves), func(t *testing.T) {
			t.Parallel()
			plat := &sizingProvider{slowProvider: slowProvider{gate: make(chan struct{})}}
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

			if err := cli.StartWindowStreamEx(7, 30, 1200, 80, false, false); err != nil {
				t.Fatal(err)
			}
			plat.wait(t, "the start", func() bool { return len(plat.starts) == 1 })
			_ = cli.ResizeWindow(7, 500, 900)
			if leaves {
				_ = cli.RestoreWindows(7)
			}
			_ = cli.RefreshState()
			time.Sleep(300 * time.Millisecond)
			if got := plat.sized(); len(got) != 0 {
				t.Fatalf("sized before its stream started: %v", got)
			}
			close(plat.gate)
			if leaves {
				time.Sleep(500 * time.Millisecond)
				if got := plat.sized(); len(got) != 0 {
					t.Fatalf("sized after the device left it: %v", got)
				}
				return
			}
			plat.wait(t, "the size", func() bool { return len(plat.sizes) == 1 && plat.sizes[0] == "7 500x900" })
			_ = cli.RestoreWindows(7)
			plat.wait(t, "its size back", func() bool { return len(plat.sizes) == 2 && plat.sizes[1] == "7 1300x800" })
		})
	}
}
