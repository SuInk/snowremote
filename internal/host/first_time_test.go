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
	"anyremote/internal/tailnet"
)

// A device on the computer's Tailscale account is asked about until it was allowed, whatever name it
// has there: before that it gets nothing, not even a still. Only one let in unasked by an older version
// as the Tailscale built into SnowRemote keeps coming in, by its key.
func TestSameTailscaleAccountAsksFirst(t *testing.T) {
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir()})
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
	var peer atomic.Pointer[tailnet.Owned]
	ownApp := &tailnet.Owned{Login: "me@example.com", Same: true}
	builtIn := &tailnet.Owned{Login: "me@example.com", Same: true, BuiltIn: true}
	peer.Store(ownApp)
	srv.SetTailnetOwner(func(context.Context, string) (tailnet.Owned, bool) {
		p := peer.Load()
		if p == nil {
			return tailnet.Owned{}, false
		}
		return *p, true
	})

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
	var asked atomic.Int32
	var answer atomic.Bool
	refused := func(what string, err error, n int32) {
		t.Helper()
		var denied *clientconn.ErrPairingDenied
		if !errors.As(err, &denied) || asked.Load() != n {
			t.Fatalf("%s: %v, asked %d, want refused after %d", what, err, asked.Load(), n)
		}
	}
	letIn := func(what string, err error, n int32) {
		t.Helper()
		if err != nil || asked.Load() != n {
			t.Fatalf("%s: %v, asked %d, want in after %d", what, err, asked.Load(), n)
		}
	}

	// Nobody to ask: not in.
	pc := device()
	refused("nobody to ask", connect(pc, false, false), 0)
	refused("nobody to ask, asking", connect(pc, true, false), 0)
	// Let in unasked by an older version: trusted, but never allowed.
	if err := srv.TrustUnasked(pc.Identity().DeviceID, "leisure", pc.Identity().PublicKeyBase64()); err != nil {
		t.Fatal(err)
	}
	srv.SetPairingApprover(func(_ context.Context, r host.PairingRequest) bool {
		asked.Add(1)
		if !r.SameAccount {
			t.Error("asked as about a stranger")
		}
		return answer.Load()
	})

	refused("a still", connect(pc, false, true), 0)
	refused("a still that asks", connect(pc, true, true), 0)
	refused("by itself", connect(pc, false, false), 0)
	answer.Store(true)
	letIn("allowed", connect(pc, true, false), 1)
	letIn("a still after", connect(pc, false, true), 1)
	// From the local network too, where Tailscale doesn't say whose it is; not once it is removed.
	peer.Store(nil)
	letIn("from the local network", connect(pc, false, false), 1)
	srv.RemoveTrustedPeer(pc.Identity().DeviceID)
	if err := connect(pc, false, false); err == nil {
		t.Fatal("removed, but still let in from the local network")
	}
	peer.Store(ownApp)
	refused("removed", connect(pc, false, false), 1)

	// A name like the Tailscale built into SnowRemote gives itself opens nothing.
	phone := device()
	peer.Store(builtIn)
	refused("only named so", connect(phone, false, false), 1)
	// One an older version let in that way stays in, unless the account may not control this computer.
	if err := srv.TrustUnasked(phone.Identity().DeviceID, "iPhone", phone.Identity().PublicKeyBase64()); err != nil {
		t.Fatal(err)
	}
	letIn("built in, known", connect(phone, false, false), 1)
	srv.SetAccess(false, false)
	refused("built in, account off", connect(phone, false, false), 1)
	srv.SetAccess(true, false)
	// Another account's is a stranger, whatever it calls itself.
	peer.Store(&tailnet.Owned{Login: "other@example.com", BuiltIn: true})
	if err := connect(device(), true, false); err == nil || asked.Load() != 1 {
		t.Fatalf("another account: %v, asked %d", err, asked.Load())
	}

	peer.Store(ownApp)
	answer.Store(false)
	no := device()
	refused("refused", connect(no, true, false), 2)
	refused("right after", connect(no, true, false), 2)
}

// Being in the list from before the update opens nothing on the local network: the person here is asked
// once, as about any device, and then it comes in by itself.
func TestKnownDeviceAsksOnTheLocalNetwork(t *testing.T) {
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir()})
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
	srv.SetLANAsking(true)
	srv.SetTailnetOwner(func(context.Context, string) (tailnet.Owned, bool) { return tailnet.Owned{}, false })
	srv.SetLANCheck(func(string) bool { return true })
	var asked atomic.Int32
	srv.SetPairingApprover(func(context.Context, host.PairingRequest) bool { asked.Add(1); return true })
	phone, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.TrustUnasked(phone.Identity().DeviceID, "iPhone", phone.Identity().PublicKeyBase64()); err != nil {
		t.Fatal(err)
	}
	try := func(what string, ask, want bool, n int32) {
		t.Helper()
		cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), Store: phone, AskApproval: ask, ForceTCP: true})
		if err == nil {
			_ = cli.Close()
		}
		if (err == nil) != want || asked.Load() != n {
			t.Fatalf("%s: %v, asked %d, want in %v after %d", what, err, asked.Load(), want, n)
		}
	}
	try("by itself", false, false, 0)
	try("asking", true, true, 1)
	try("by itself after", false, true, 1)
}
