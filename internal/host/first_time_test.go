package host_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
)

// A device on the computer's Tailscale account is asked about the first time: until it is allowed it
// gets nothing, not even a still. One that connected before, and a computer with nobody to ask, go on
// as they did.
func TestSameTailscaleAccountAsksFirst(t *testing.T) {
	dir := t.TempDir()
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	srv.SetAccess(true, false)
	srv.SetAccountOnly(true)
	same := atomic.Bool{}
	same.Store(true)
	srv.SetTailnetOwner(func(context.Context, string) (string, bool, bool) { return "me@example.com", same.Load(), same.Load() })

	device := func() *auth.Store {
		s, err := auth.LoadOrCreateStore(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	connect := func(s *auth.Store, ask, peek bool) error {
		cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()),
			Store: s, AskApproval: ask, Peek: peek, ForceTCP: true})
		if err == nil {
			_ = cli.Close()
		}
		return err
	}
	var denied *clientconn.ErrPairingDenied

	// Nobody to ask (anyremoted): in, as before. From then on it is known.
	old := device()
	if err := connect(old, false, false); err != nil {
		t.Fatalf("nobody to ask: %v", err)
	}

	var asked atomic.Int32
	var answer atomic.Bool
	srv.SetPairingApprover(func(_ context.Context, r host.PairingRequest) bool {
		asked.Add(1)
		if !r.SameAccount {
			t.Error("asked as about a stranger")
		}
		return answer.Load()
	})
	if err := connect(old, false, true); err != nil || asked.Load() != 0 {
		t.Fatalf("connected before: %v, asked %d", err, asked.Load())
	}

	pc := device()
	for _, peek := range []bool{true, false} {
		if err := connect(pc, false, peek); !errors.As(err, &denied) || asked.Load() != 0 {
			t.Fatalf("not asking, peek %v: %v, asked %d", peek, err, asked.Load())
		}
	}
	if err := connect(pc, true, true); !errors.As(err, &denied) || asked.Load() != 0 {
		t.Fatalf("a still must not ask: %v, asked %d", err, asked.Load())
	}
	answer.Store(true)
	if err := connect(pc, true, false); err != nil || asked.Load() != 1 {
		t.Fatalf("allowed: %v, asked %d", err, asked.Load())
	}
	if err := connect(pc, false, true); err != nil || asked.Load() != 1 {
		t.Fatalf("a still after: %v, asked %d", err, asked.Load())
	}
	// From the local network too, where Tailscale doesn't say whose it is; not once it is removed.
	same.Store(false)
	if err := connect(pc, false, false); err != nil {
		t.Fatalf("from the local network: %v", err)
	}
	srv.RemoveTrustedPeer(pc.Identity().DeviceID)
	if err := connect(pc, false, false); err == nil {
		t.Fatal("removed, but still let in from the local network")
	}
	same.Store(true)
	if err := connect(pc, false, false); !errors.As(err, &denied) {
		t.Fatalf("removed: %v", err)
	}

	answer.Store(false)
	no := device()
	if err := connect(no, true, false); !errors.As(err, &denied) || asked.Load() != 2 {
		t.Fatalf("refused: %v, asked %d", err, asked.Load())
	}
	if err := connect(no, true, false); !errors.As(err, &denied) || asked.Load() != 2 {
		t.Fatalf("right after: %v, asked %d", err, asked.Load())
	}
}
