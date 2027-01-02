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
	mu       sync.Mutex
	starts   []platform.StreamOptions
	captures []context.Context
	fits     [][2]int
}

func (p *fitProvider) ListDisplays() ([]protocol.DisplayInfo, error) {
	return []protocol.DisplayInfo{{DisplayID: fakeDisplay, Name: "Fake", Main: true, Bounds: protocol.Rect{Width: 1920, Height: 1080}}}, nil
}

func (p *fitProvider) StartWindowStream(ctx context.Context, opts platform.StreamOptions, _ func(platform.CapturedFrame)) (platform.StreamController, error) {
	p.mu.Lock()
	p.starts = append(p.starts, opts)
	p.captures = append(p.captures, ctx)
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

func connectDisplay(t *testing.T, plat platform.Provider, callbacks clientconn.Callbacks) *clientconn.Client {
	t.Helper()
	cli, _ := displaySession(t, plat, callbacks)
	return cli
}

func displaySession(t *testing.T, plat platform.Provider, callbacks clientconn.Callbacks) (*clientconn.Client, func()) {
	t.Helper()
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: plat})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Shutdown() })
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true, Callbacks: callbacks,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close() })
	return cli, func() { srv.DisconnectClient(store.Identity().DeviceID) }
}

func TestDisplayRestoreIntent(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"host", platform.ErrViewerStopped},
		{"viewer", platform.ErrViewerStopped},
		{"stop", platform.ErrViewerStopped},
		{"network", context.Canceled},
		{"background", platform.ErrViewerAway},
		{"restart", context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &fitProvider{}
			cli, disconnectHost := displaySession(t, p, clientconn.Callbacks{})
			cli.SetDisplayFit(393, 852)
			start := func() error { return cli.StartWindowStreamEx(fakeDisplay, 30, 1200, 80, false, false) }
			if err := start(); err != nil {
				t.Fatal(err)
			}
			p.wait(t, "capture started", func() bool { return len(p.captures) > 0 })
			p.mu.Lock()
			ctx := p.captures[0]
			p.mu.Unlock()
			var err error
			switch tc.name {
			case "host":
				disconnectHost()
			case "viewer":
				cli.Disconnect()
			case "stop":
				err = cli.StopWindowStream()
			case "network":
				err = cli.Close()
			case "background":
				err = cli.StopStreamsAway()
			case "restart":
				err = start()
			}
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-ctx.Done():
				if got := context.Cause(ctx); got != tc.want {
					t.Fatalf("capture stopped with %v, want %v", got, tc.want)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("capture still running")
			}
		})
	}
}

// A phone that asks for a display shaped like its screen gets the host to show the display through
// a virtual screen of that shape, reshaped as the phone turns; a window's stream never is.
func TestDisplayStreamCarriesThePhonesShape(t *testing.T) {
	plat := &fitProvider{}
	cli := connectDisplay(t, plat, clientconn.Callbacks{})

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

// A cancelled capture still owns the phone-shaped display until the native stop finishes.
type releasingDisplay struct {
	fitProvider
	stopping, released, overlap chan struct{}
}

type releasingCtrl struct {
	platform.StreamController
	done <-chan struct{}
}

func (c releasingCtrl) CaptureDone() <-chan struct{} { return c.done }

func (p *releasingDisplay) StartWindowStream(ctx context.Context, opts platform.StreamOptions, send func(platform.CapturedFrame)) (platform.StreamController, error) {
	ctrl, err := p.fitProvider.StartWindowStream(ctx, opts, send)
	if opts.FitWidth > 0 {
		context.AfterFunc(ctx, func() { close(p.stopping) })
		send(platform.CapturedFrame{WindowID: opts.WindowID, Width: 393, Height: 852, Codec: protocol.CodecJPEG, Data: []byte("phone")})
		return releasingCtrl{ctrl, p.released}, err
	}
	select {
	case <-p.released:
	default:
		close(p.overlap)
		return ctrl, err
	}
	send(platform.CapturedFrame{WindowID: opts.WindowID, Width: 1920, Height: 1080, Codec: protocol.CodecJPEG, Data: []byte("desktop")})
	return ctrl, err
}

func TestDisplayStreamWaitsForPhoneScreenRelease(t *testing.T) {
	plat := &releasingDisplay{stopping: make(chan struct{}), released: make(chan struct{}), overlap: make(chan struct{})}
	frames := make(chan protocol.VideoFrame, 1)
	cli := connectDisplay(t, plat, clientconn.Callbacks{OnVideoFrame: func(f protocol.VideoFrame) { frames <- f }})
	start := func(w, h int) {
		cli.SetDisplaySize(w, h)
		if err := cli.StartWindowStreamEx(fakeDisplay, 30, 1920, 80, false, false); err != nil {
			t.Fatal(err)
		}
	}
	picture := func(w, h uint32) {
		t.Helper()
		select {
		case <-plat.overlap:
			t.Fatal("capturing the desktop before releasing the phone screen")
		case f := <-frames:
			if f.WindowID != fakeDisplay || f.Width != w || f.Height != h {
				t.Fatalf("want %dx%d, got %+v", w, h, f)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("no %dx%d picture", w, h)
		}
	}
	start(393, 852)
	picture(393, 852)
	start(0, 0)
	select {
	case <-plat.stopping:
	case <-time.After(3 * time.Second):
		t.Fatal("phone capture was not stopped")
	}
	// Hold the old display while the worker has a chance to start the next capture.
	select {
	case <-plat.overlap:
		t.Fatal("capturing the desktop before releasing the phone screen")
	case <-time.After(50 * time.Millisecond):
	}
	close(plat.released)
	picture(1920, 1080)
}
