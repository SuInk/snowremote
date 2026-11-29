package host_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
)

func startHost(t *testing.T, ctx context.Context, pin string) (*host.Server, string) {
	t.Helper()
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: pin})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Shutdown() })
	return srv, fmt.Sprintf("127.0.0.1:%d", srv.Port())
}

// A phone that reaches computer A but not B gets to B through A, with its own end-to-end handshake
// with B; A refuses a phone it doesn't trust.
func TestForwardThroughAnotherComputer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, aEP := startHost(t, ctx, "111111")
	b, bEP := startHost(t, ctx, "222222")
	a.AddPeer(b.HostInfo(), bEP)

	phone, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	via := clientconn.FormatForwardEndpoint(aEP, b.HostInfo().HostID)

	// A doesn't know the phone yet: no passing on.
	if _, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: via, PIN: "222222", Store: phone}); !errors.Is(err, clientconn.ErrForwardRefused) {
		t.Fatalf("untrusted phone through A: %v, want ErrForwardRefused", err)
	}

	// Pair with A; now A lists B and passes the phone on.
	cliA, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: aEP, PIN: "111111", Store: phone})
	if err != nil {
		t.Fatalf("pair with A: %v", err)
	}
	cliA.Close()
	peers, err := clientconn.FetchPeers(ctx, aEP, phone.Identity())
	if err != nil || len(peers) != 1 || peers[0].HostID != b.HostInfo().HostID {
		t.Fatalf("A's peers: %v %v", peers, err)
	}

	// B still asks for its own pairing code: A only passes bytes on.
	if _, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: via, Store: phone}); !errors.Is(err, clientconn.ErrPINRequired) {
		t.Fatalf("through A without B's code: %v, want ErrPINRequired", err)
	}
	cliB, snap, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: via, PIN: "222222", Store: phone})
	if err != nil {
		t.Fatalf("through A to B: %v", err)
	}
	defer cliB.Close()
	if snap.Host.HostID != b.HostInfo().HostID {
		t.Fatalf("reached %s, want B %s", snap.Host.HostID, b.HostInfo().HostID)
	}
	if err := cliB.RefreshState(); err != nil {
		t.Fatalf("talking to B through A: %v", err)
	}
}
