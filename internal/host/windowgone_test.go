package host

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// closingWindows has windows that can be closed: 7, and 8 that was closed all along.
type closingWindows struct {
	platform.Provider
	gone atomic.Bool
}

func (w *closingWindows) WindowGone(id uint32) bool { return id == 8 || w.gone.Load() }

func (w *closingWindows) StartWindowStream(_ context.Context, o platform.StreamOptions, _ func(platform.CapturedFrame)) (platform.StreamController, error) {
	if w.WindowGone(o.WindowID) {
		return nil, errors.New("no such window")
	}
	return quietStream{}, nil
}

type quietStream struct{}

func (quietStream) Update(platform.StreamOptions) {}

// The phone is told when the window it watches is closed, when it is back, and when it was closed
// before it was picked; of a display it hears nothing.
func TestPhoneHearsWindowClosed(t *testing.T) {
	old := goneEvery
	goneEvery = 20 * time.Millisecond
	defer func() { goneEvery = old }()
	base, err := platform.NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	w := &closingWindows{Provider: base}
	srv, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246801", Platform: w})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	phone, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	told := make(chan protocol.WindowGone, 16)
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: srv.ln.Addr().String(), PIN: "246801", Store: phone, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnWindowGone: func(g protocol.WindowGone) { told <- g }},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	want := func(what string, g protocol.WindowGone) {
		t.Helper()
		select {
		case got := <-told:
			if got != g {
				t.Fatalf("%s: told %+v, want %+v", what, got, g)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: told nothing", what)
		}
	}
	silent := func(what string) {
		t.Helper()
		select {
		case got := <-told:
			t.Fatalf("%s: told %+v", what, got)
		case <-time.After(300 * time.Millisecond):
		}
	}
	start := func(id uint32) {
		t.Helper()
		if err := cli.StartWindowStream(id, 30, 800, 60, false); err != nil {
			t.Fatal(err)
		}
	}
	start(7)
	silent("an open window")
	w.gone.Store(true)
	want("closed", protocol.WindowGone{WindowID: 7, Gone: true})
	silent("said once")
	w.gone.Store(false)
	want("back", protocol.WindowGone{WindowID: 7})
	start(8)
	want("closed before it was picked", protocol.WindowGone{WindowID: 8, Gone: true})
	start(protocol.DisplayStreamFlag | 1)
	w.gone.Store(true)
	silent("a display")
}
