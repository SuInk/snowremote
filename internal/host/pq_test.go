package host_test

import (
	"context"
	"fmt"
	"testing"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
)

// A connection between two current builds is post-quantum, and both ends remember it, so a later
// handshake without ML-KEM is refused.
func TestPostQuantumHandshakePins(t *testing.T) {
	hostDir, clientDir := t.TempDir(), t.TempDir()
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: hostDir, FixedPIN: "654321"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	clientStore, err := auth.LoadOrCreateStore(clientDir, "")
	if err != nil {
		t.Fatal(err)
	}
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "654321", Store: clientStore,
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	cli.Close()
	if !clientStore.PQPinned(snap.Host.HostID) {
		t.Fatal("the client should remember the computer speaks ML-KEM")
	}
	hostStore, err := auth.LoadOrCreateStore(hostDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !hostStore.PQPinned(clientStore.Identity().DeviceID) {
		t.Fatal("the computer should remember the device speaks ML-KEM")
	}
}
