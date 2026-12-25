package host

import (
	"context"
	"strings"
	"testing"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
)

// A computer lets in only devices on its own Tailscale account (checked with its Tailscale node,
// which a test doesn't run) or, when started with one, by its fixed pairing code; a device let in
// once comes back without either.
func TestOnlyTailnetOrFixedCode(t *testing.T) {
	start := func(pin string) *Server {
		srv, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: pin})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		if err := srv.Start(ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = srv.Shutdown() })
		return srv
	}
	phone, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}

	open := start("")
	_, _, err = clientconn.Connect(clientconn.ConnectOptions{Endpoint: open.ln.Addr().String(), Store: phone, ForceTCP: true})
	if err == nil || !strings.Contains(err.Error(), "AnyRemote 账号") {
		t.Fatalf("a stranger got in, or not with the account reason: %v", err)
	}

	coded := start("24681357")
	ep := coded.ln.Addr().String()
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, PIN: "24681357", Store: phone, ForceTCP: true})
	if err != nil {
		t.Fatalf("with the fixed code: %v", err)
	}
	cli.Close()
	cli, _, err = clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, Store: phone, ForceTCP: true})
	if err != nil {
		t.Fatalf("coming back: %v", err)
	}
	cli.Close()
}
