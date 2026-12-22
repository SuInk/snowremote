package host_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// updates is a movie that notes the settings its stream was given last.
type updates struct {
	movie
	last platform.StreamOptions
}

type updatesCtrl struct {
	platform.StreamController
	u *updates
}

func (c updatesCtrl) Update(o platform.StreamOptions) {
	c.u.mu.Lock()
	c.u.last = o
	c.u.mu.Unlock()
}

func (u *updates) StartWindowStream(ctx context.Context, opts platform.StreamOptions, f func(platform.CapturedFrame)) (platform.StreamController, error) {
	ctrl, err := u.movie.StartWindowStream(ctx, opts, f)
	if err != nil {
		return nil, err
	}
	u.mu.Lock()
	u.last = opts
	u.mu.Unlock()
	return updatesCtrl{ctrl, u}, nil
}

// A device with a 120 Hz screen gets 60 pictures a second at first, 120 and a higher bitrate once
// the network was seen to keep up, and 60 again as soon as it is on a metered one.
func TestBoostEndToEnd(t *testing.T) {
	t.Setenv("ANYREMOTE_SCREEN_120", "1")
	plat := &updates{}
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
	last := func() platform.StreamOptions {
		plat.mu.Lock()
		defer plat.mu.Unlock()
		return plat.last
	}
	until := func(what string, ok func(platform.StreamOptions) bool) {
		t.Helper()
		for end := time.Now().Add(9 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if ok(last()) {
				return
			}
		}
		t.Fatalf("%s: %+v", what, last())
	}

	cli.SetStreamCodec("hevc")
	if err := cli.StartWindowStreamEx(protocol.DisplayStreamFlag|1, 120, 3840, 84, false, true); err != nil {
		t.Fatal(err)
	}
	until("a start as usual", func(o platform.StreamOptions) bool { return o.MaxFPS == 60 && !o.Boost && o.ScreenHz == 120 })
	until("more once the network keeps up", func(o platform.StreamOptions) bool { return o.MaxFPS == 120 && o.Boost && o.MaxWidth == 3840 })

	cli.SetBoost(false)
	if err := cli.UpdateWindowStreamEx(protocol.DisplayStreamFlag|1, 60, 2880, 84, false, true); err != nil {
		t.Fatal(err)
	}
	until("as usual on a metered network", func(o platform.StreamOptions) bool { return o.MaxFPS == 60 && !o.Boost && o.MaxWidth == 2880 })
}
