package host_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/platform"
)

type noPicture struct{ iconProvider }

func (*noPicture) StartWindowStream(context.Context, platform.StreamOptions, func(platform.CapturedFrame)) (platform.StreamController, error) {
	return nil, errors.New("no picture")
}

// A device whose picture couldn't start isn't watching: the computer mustn't say it is controlled.
func TestFailedStreamIsNotWatched(t *testing.T) {
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: &noPicture{}})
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
	failed := make(chan string, 4)
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnError: func(code, _ string) { failed <- code }},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	if err := cli.StartWindowStream(7, 10, 640, 50, false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-failed:
	case <-time.After(20 * time.Second):
		t.Fatal("no word of the failure")
	}
	if cl := srv.ActiveClients(); len(cl) != 1 || cl[0].StreamingWindowID != 0 {
		t.Fatalf("clients: %+v", cl)
	}
}
