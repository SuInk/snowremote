package host_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// screenProvider is a Mac whose phone-shaped screen comes only once gate is closed. Its streams
// send pictures until stopped: 1920 wide of the display as it is, 1200 wide of the phone's shape.
type screenProvider struct {
	fitProvider
	gate       chan struct{}
	ready      atomic.Bool
	plainEnded atomic.Bool
	overlapped atomic.Bool // the phone-shaped screen was begun with the other capture running
}

func (p *screenProvider) PhoneScreenReady(uint32) bool { return p.ready.Load() }

func (p *screenProvider) StartWindowStream(ctx context.Context, opts platform.StreamOptions, f func(platform.CapturedFrame)) (platform.StreamController, error) {
	c, err := p.fitProvider.StartWindowStream(ctx, opts, f)
	w := uint32(1920)
	if opts.FitWidth > 0 {
		if !p.ready.Load() && !p.plainEnded.Load() {
			p.overlapped.Store(true)
		}
		<-p.gate
		w = 1200
	}
	go func() {
		for n := uint64(1); ; n++ {
			select {
			case <-ctx.Done():
				if opts.FitWidth == 0 {
					p.plainEnded.Store(true)
				}
				return
			case <-time.After(10 * time.Millisecond):
				f(platform.CapturedFrame{Seq: n, WindowID: opts.WindowID, Width: w, Height: 1000, Codec: protocol.CodecJPEG, Data: []byte(fmt.Sprint(w, n))})
			}
		}
	}()
	return c, err
}

type keyCtrl struct {
	platform.StreamController
	keys *atomic.Int32
}

func (k keyCtrl) RequestKeyframe() { k.keys.Add(1) }

type delayedKeyProvider struct {
	screenProvider
	keys atomic.Int32
}

func (p *delayedKeyProvider) StartWindowStream(ctx context.Context, opts platform.StreamOptions, f func(platform.CapturedFrame)) (platform.StreamController, error) {
	c, err := p.screenProvider.StartWindowStream(ctx, opts, f)
	return keyCtrl{StreamController: c, keys: &p.keys}, err
}

func TestEarlyKeyframeRequestDeliveredOnceCaptureStarts(t *testing.T) {
	plat := &delayedKeyProvider{screenProvider: screenProvider{gate: make(chan struct{})}}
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
	plat.wait(t, "capture blocked on phone screen", func() bool { return len(plat.starts) == 2 })
	// Surface attaches on the client before startCapture finishes and sets ws.ctrl.
	if err := cli.RequestKeyframe(fakeDisplay); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	close(plat.gate)
	plat.wait(t, "deferred keyframe request delivered", func() bool { return plat.keys.Load() >= 1 })
}

// The phone gets a picture of the display as it is before its phone-shaped screen is begun; then the
// new shape takes over for good. With the screen there already, nothing else is started.
func TestDisplayShowsBeforeItsPhoneScreenIsMade(t *testing.T) {
	plat := &screenProvider{gate: make(chan struct{})}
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
	var width atomic.Uint32
	var wentBack atomic.Bool
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnVideoFrame: func(f protocol.VideoFrame) {
			if width.Swap(f.Width) == 1200 && f.Width != 1200 {
				wentBack.Store(true)
			}
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	cli.SetDisplayFit(393, 852)
	start := func() {
		if err := cli.StartWindowStreamEx(fakeDisplay, 30, 1200, 80, false, false); err != nil {
			t.Fatal(err)
		}
	}
	start()
	plat.wait(t, "the display as it is, meanwhile", func() bool { return width.Load() == 1920 && len(plat.starts) == 2 })
	close(plat.gate)
	plat.wait(t, "the phone's shape", func() bool { return width.Load() == 1200 && plat.plainEnded.Load() })
	time.Sleep(100 * time.Millisecond)
	if plat.overlapped.Load() {
		t.Fatal("the phone-shaped screen was begun while the display as it is was still captured")
	}
	if wentBack.Load() {
		t.Fatal("the display as it is came back after the phone's shape")
	}

	plat.ready.Store(true)
	start()
	plat.wait(t, "one start with the screen there", func() bool { return len(plat.starts) == 3 && plat.starts[2].FitWidth == 393 })
}
