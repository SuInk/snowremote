package host_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
)

func ask(ep string, s *auth.Store) error {
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, Store: s, ForceTCP: true, AskApproval: true})
	if err == nil {
		_ = cli.Close()
	}
	return err
}

func plain(ep string, s *auth.Store) error {
	cli, err := connectNoPIN(ep, s)
	if err == nil {
		_ = cli.Close()
	}
	return err
}

// Whoever signs in to the account puts a device on its list. That lets the device ask, and nothing else,
// until the person at the computer allows it; taking it off the account shuts it out again.
func TestAccountDeviceAsksFirst(t *testing.T) {
	dir := t.TempDir()
	srv, ep := startTestHost(t, dir)
	srv.SetAccess(true, false)
	srv.SetAccountOnly(true)
	hostStore, err := auth.LoadOrCreateStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32
	var yes atomic.Bool
	srv.SetPairingApprover(func(_ context.Context, r host.PairingRequest) bool {
		asked.Add(1)
		if !r.OnAccount || r.SameAccount {
			t.Errorf("asked as %+v", r)
		}
		return yes.Load()
	})
	phone, thief := newStore(t), newStore(t)
	acct := newChain(t, "a", hostStore)
	acct.add(signerOf(t, phone), phone)
	acct.add(signerOf(t, thief), thief)
	for _, s := range []*auth.Store{phone, thief} {
		if err := s.SetAccountChain("a", acct.records()); err != nil {
			t.Fatal(err)
		}
	}
	if err := srv.SetAccountChain("a", acct.records()); err != nil {
		t.Fatal(err)
	}
	var denied *clientconn.ErrPairingDenied
	if err := plain(ep, phone); !errors.As(err, &denied) || asked.Load() != 0 {
		t.Fatalf("not asking: %v, asked %d", err, asked.Load())
	}
	yes.Store(true)
	if err := ask(ep, phone); err != nil || asked.Load() != 1 {
		t.Fatalf("allowed: %v, asked %d", err, asked.Load())
	}
	if err := plain(ep, phone); err != nil || asked.Load() != 1 {
		t.Fatalf("again: %v, asked %d", err, asked.Load())
	}
	yes.Store(false)
	if err := ask(ep, thief); !errors.As(err, &denied) || asked.Load() != 2 {
		t.Fatalf("refused: %v, asked %d", err, asked.Load())
	}
	// The thief lets in a friend: no better than the thief.
	friend := newStore(t)
	acct.add(signerOf(t, thief), friend)
	if err := friend.SetAccountChain("a", acct.records()); err != nil {
		t.Fatal(err)
	}
	if err := srv.SetAccountChain("a", acct.records()); err != nil {
		t.Fatal(err)
	}
	if err := plain(ep, friend); !errors.As(err, &denied) {
		t.Fatalf("let in by one not let in: %v", err)
	}
	// One the allowed phone approves is asked about like any other: being allowed isn't passed on.
	tablet := newStore(t)
	acct.add(signerOf(t, phone), tablet)
	if err := srv.SetAccountChain("a", acct.records()); err != nil {
		t.Fatal(err)
	}
	if err := plain(ep, tablet); !errors.As(err, &denied) || asked.Load() != 2 {
		t.Fatalf("approved on an allowed device: %v, asked %d", err, asked.Load())
	}
	yes.Store(true)
	if err := ask(ep, tablet); err != nil || asked.Load() != 3 {
		t.Fatalf("the tablet, allowed: %v, asked %d", err, asked.Load())
	}
	// Stills and connections an app makes by itself never bring up the question.
	pad := newStore(t)
	acct.add(signerOf(t, pad), pad)
	if err := srv.SetAccountChain("a", acct.records()); err != nil {
		t.Fatal(err)
	}
	for _, asks := range []bool{false, true} {
		cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, Store: pad, ForceTCP: true, Peek: true, AskApproval: asks})
		if err == nil {
			_ = cli.Close()
		}
		if !errors.As(err, &denied) || asked.Load() != 3 {
			t.Fatalf("a still: %v, asked %d", err, asked.Load())
		}
	}
	acct.remove(signerOf(t, hostStore), phone)
	if err := srv.SetAccountChain("a", acct.records()); err != nil {
		t.Fatal(err)
	}
	if err := plain(ep, phone); err == nil {
		t.Fatal("removed from the account, but still in")
	}
}

// Devices listed when the version before last wrote the list keep coming in; later ones ask.
func TestAccountDevicesFromBeforeStay(t *testing.T) {
	dir := t.TempDir()
	hostStore, err := auth.LoadOrCreateStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	old, late := newStore(t), newStore(t)
	acct := newChain(t, "a", hostStore)
	acct.add(signerOf(t, old), old)
	raw, _ := json.Marshal(map[string]any{"account_id": "a", "records": acct.records()})
	if err := os.WriteFile(filepath.Join(dir, "account_chain.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		s, err := auth.LoadOrCreateStore(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		s.KeepAccess()
		if id := old.Identity(); !s.IsTrusted(id.DeviceID, id.PublicKeyBase64()) {
			t.Fatalf("%s: locked out", when)
		}
		if id := late.Identity(); s.IsTrusted(id.DeviceID, id.PublicKeyBase64()) {
			t.Fatalf("%s: a new one came in unasked", when)
		}
	}
	check("after the update")
	acct.add(signerOf(t, late), late)
	s, _ := auth.LoadOrCreateStore(dir, "")
	s.KeepAccess()
	if err := s.SetAccountChain("a", acct.records()); err != nil {
		t.Fatal(err)
	}
	check("after a new device")
	// Taken off and signed in again: new.
	acct.remove(signerOf(t, hostStore), old)
	acct.add(signerOf(t, old), old)
	if err := s.SetAccountChain("a", acct.records()); err != nil {
		t.Fatal(err)
	}
	if id := old.Identity(); s.IsTrusted(id.DeviceID, id.PublicKeyBase64()) {
		t.Fatal("removed and back, but not asked about")
	}
}

// A device can't hand a computer a list on which it added itself or took others off; the computer reads
// the account service's instead, and the device connecting waits for that.
func TestListComesFromTheService(t *testing.T) {
	dir := t.TempDir()
	srv, ep := startTestHost(t, dir)
	srv.SetAccess(true, false)
	srv.SetAccountOnly(true)
	hostStore, _ := auth.LoadOrCreateStore(dir, "")
	mine, thief := newStore(t), newStore(t)
	acct := newChain(t, "a", hostStore)
	acct.add(signerOf(t, hostStore), mine)
	if err := srv.SetAccountChain("a", acct.records()); err != nil {
		t.Fatal(err)
	}
	acct.add(signerOf(t, thief), thief)
	acct.remove(signerOf(t, thief), mine)
	if err := thief.SetAccountChain("a", acct.records()); err != nil {
		t.Fatal(err)
	}
	if err := ask(ep, thief); err == nil {
		t.Fatal("came in")
	}
	if srv.IsAccountDevice(thief.Identity().DeviceID) || !srv.IsAccountDevice(mine.Identity().DeviceID) {
		t.Fatal("the computer took the thief's list")
	}

	// A new device of the person's own, which the service knows and this computer doesn't yet.
	phone := newStore(t)
	real := newChain(t, "b", hostStore)
	srv.ClearAccountChain()
	if err := srv.SetAccountChain("b", real.records()); err != nil {
		t.Fatal(err)
	}
	real.add(signerOf(t, phone), phone)
	if err := phone.SetAccountChain("b", real.records()); err != nil {
		t.Fatal(err)
	}
	srv.SetPairingApprover(func(context.Context, host.PairingRequest) bool { return true })
	srv.SetChainRefresh(func() {
		go func() {
			if err := srv.SetAccountChain("b", real.records()); err != nil {
				t.Error(err)
			}
		}()
	})
	if err := ask(ep, phone); err != nil {
		t.Fatalf("just signed in: %v", err)
	}
}
