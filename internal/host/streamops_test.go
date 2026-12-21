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
