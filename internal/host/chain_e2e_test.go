package host_test

import (
	"context"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/devicechain"
	"anyremote/internal/host"
)

// chain builds an account's device chain the way the devices on it would sign it.
type chain struct {
	t    *testing.T
	st   *devicechain.State
	recs []devicechain.Record
	rec  *devicechain.Signer
}

func newChain(t *testing.T, accountID string, first *auth.Store) *chain {
	t.Helper()
	rec, err := devicechain.RecoverySigner(devicechain.NewRecoveryCode())
	if err != nil {
		t.Fatal(err)
	}
	c := &chain{t: t, st: devicechain.NewState(accountID), rec: rec}
	s := signerOf(t, first)
	k, rk := s.Keys(), rec.Keys()
	c.append(s, devicechain.Record{Op: devicechain.OpGenesis, DeviceID: s.ID, DeviceName: "first", Platform: "mac", DeviceKeys: &k, Recovery: &rk})
	return c
}

func signerOf(t *testing.T, st *auth.Store) *devicechain.Signer {
	t.Helper()
	s, err := devicechain.DeviceSigner(st.Identity().PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (c *chain) append(by *devicechain.Signer, r devicechain.Record) {
	c.t.Helper()
	rec, err := c.st.Next(by, r, time.Now().Unix())
	if err != nil {
		c.t.Fatal(err)
	}
	if err := c.st.Apply(rec); err != nil {
		c.t.Fatal(err)
	}
	c.recs = append(c.recs, rec)
}

func (c *chain) add(by *devicechain.Signer, dev *auth.Store) {
	c.t.Helper()
	s := signerOf(c.t, dev)
	k := s.Keys()
	c.append(by, devicechain.Record{Op: devicechain.OpAdd, DeviceID: s.ID, DeviceName: "device", Platform: "ios", DeviceKeys: &k})
}

func (c *chain) remove(by *devicechain.Signer, dev *auth.Store) {
	c.t.Helper()
	c.append(by, devicechain.Record{Op: devicechain.OpRemove, DeviceID: dev.Identity().DeviceID})
}

func (c *chain) records() []devicechain.Record { return append([]devicechain.Record(nil), c.recs...) }

func newStore(t *testing.T) *auth.Store {
	t.Helper()
	s, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func connectNoPIN(endpoint string, s *auth.Store) (*clientconn.Client, error) {
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: endpoint, Store: s, ForceTCP: true})
	return cli, err
}

// A phone on the computer's account connects with no pairing code; devices that aren't on it still need
// one, and a device taken off the account is turned away and dropped.
func TestChainDevicesConnectWithoutPairingCode(t *testing.T) {
	hostDir := t.TempDir()
	srv, endpoint := startTestHost(t, hostDir)
	hostStore, err := auth.LoadOrCreateStore(hostDir, "")
	if err != nil {
		t.Fatal(err)
	}
	phone, stranger := newStore(t), newStore(t)

	acct := newChain(t, "acct-1", hostStore)
	acct.add(signerOf(t, hostStore), phone)
	if err := srv.SetAccountChain("acct-1", acct.records()); err != nil {
		t.Fatalf("host SetAccountChain: %v", err)
	}
	if err := phone.SetAccountChain("acct-1", acct.records()); err != nil {
		t.Fatalf("phone SetAccountChain: %v", err)
	}

	cli, err := connectNoPIN(endpoint, phone)
	if err != nil {
		t.Fatalf("a device on the account should connect without a code: %v", err)
	}
	if len(srv.TrustedPeers()) != 0 {
		t.Fatal("a device let in through the account must not be written to the paired list")
	}

	// Not on the account: a code, as before.
	if _, err := connectNoPIN(endpoint, stranger); !refused(err) {
		t.Fatalf("a device not on the account: want ErrPINRequired, got %v", err)
	}
	// A chain of the stranger's own, even one that lists the computer, is not the computer's account.
	fake := newChain(t, "acct-1", stranger)
	fake.add(signerOf(t, stranger), hostStore)
	fake.add(signerOf(t, stranger), newStore(t))
	if err := stranger.SetAccountChain("acct-1", fake.records()); err != nil {
		t.Fatal(err)
	}
	if _, err := connectNoPIN(endpoint, stranger); !refused(err) {
		t.Fatalf("a forged chain: want ErrPINRequired, got %v", err)
	}
	if err := srv.SetAccountChain("acct-1", fake.records()); err == nil {
		t.Fatal("the computer took a chain with another genesis for its account")
	}

	// The computer removes the phone: the connected phone is dropped and can't come back without a code.
	acct.remove(signerOf(t, hostStore), phone)
	if err := srv.SetAccountChain("acct-1", acct.records()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the removed phone to be dropped", func() bool { return len(srv.ActiveClients()) == 0 })
	cli.Close()
	if _, err := connectNoPIN(endpoint, phone); !refused(err) {
		t.Fatalf("a removed device: want ErrPINRequired, got %v", err)
	}
	// Handing the computer the older chain, with the phone still on it, changes nothing.
	if err := srv.SetAccountChain("acct-1", acct.records()[:2]); err != nil {
		t.Fatalf("an older chain should just be ignored: %v", err)
	}
	if _, err := connectNoPIN(endpoint, phone); !refused(err) {
		t.Fatalf("after an old chain: want ErrPINRequired, got %v", err)
	}
}

// A computer whose chain is behind learns the newer records from the device connecting, so a phone
// added while the computer was offline can ask to be allowed, and a removal another device knows of
// reaches the computer the same way.
func TestChainBroughtByConnectingDevice(t *testing.T) {
	hostDir := t.TempDir()
	srv, endpoint := startTestHost(t, hostDir)
	hostStore, err := auth.LoadOrCreateStore(hostDir, "")
	if err != nil {
		t.Fatal(err)
	}
	phone, tablet := newStore(t), newStore(t)

	acct := newChain(t, "acct-2", hostStore)
	if err := srv.SetAccountChain("acct-2", acct.records()); err != nil { // the computer knows only itself
		t.Fatal(err)
	}
	acct.add(signerOf(t, hostStore), tablet)
	acct.add(signerOf(t, tablet), phone) // the tablet let the phone in while the computer was away
	if err := phone.SetAccountChain("acct-2", acct.records()); err != nil {
		t.Fatal(err)
	}
	srv.SetAccess(true, false)
	srv.SetAccountOnly(true)
	srv.SetPairingApprover(func(context.Context, host.PairingRequest) bool { return true })
	if err := plain(endpoint, phone); err == nil {
		t.Fatal("in on another device's word")
	}
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: endpoint, Store: phone, ForceTCP: true, AskApproval: true})
	if err != nil {
		t.Fatalf("the phone should bring the computer up to date and be allowed: %v", err)
	}
	defer cli.Close()

	// The tablet takes the phone off the account; the tablet's next connection tells the computer.
	acct.remove(signerOf(t, tablet), phone)
	if err := tablet.SetAccountChain("acct-2", acct.records()); err != nil {
		t.Fatal(err)
	}
	tcli, err := connectNoPIN(endpoint, tablet)
	if err != nil {
		t.Fatalf("tablet: %v", err)
	}
	defer tcli.Close()
	waitUntil(t, "the phone to be dropped", func() bool { return len(srv.ActiveClients()) == 1 })
	if _, err := connectNoPIN(endpoint, phone); !refused(err) {
		t.Fatalf("the removed phone: want ErrPINRequired, got %v", err)
	}
}

// A computer taken off its own account trusts nobody through it.
func TestChainComputerRemovedTrustsNobody(t *testing.T) {
	hostDir := t.TempDir()
	srv, endpoint := startTestHost(t, hostDir)
	hostStore, err := auth.LoadOrCreateStore(hostDir, "")
	if err != nil {
		t.Fatal(err)
	}
	phone := newStore(t)
	acct := newChain(t, "acct-3", phone) // the phone started the account
	acct.add(signerOf(t, phone), hostStore)
	if err := srv.SetAccountChain("acct-3", acct.records()); err != nil {
		t.Fatal(err)
	}
	// Allowed at the computer once: from then on it takes the phone's word about the account.
	srv.SetAccess(true, false)
	srv.SetAccountOnly(true)
	srv.SetPairingApprover(func(context.Context, host.PairingRequest) bool { return true })
	if err := phone.SetAccountChain("acct-3", acct.records()); err != nil {
		t.Fatal(err)
	}
	if err := ask(endpoint, phone); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the phone to be gone", func() bool { return len(srv.ActiveClients()) == 0 })
	acct.remove(signerOf(t, phone), hostStore)
	if err := phone.SetAccountChain("acct-3", acct.records()); err != nil {
		t.Fatal(err)
	}
	// The phone brings the record removing the computer and is turned away; after that the computer
	// lets nobody in through the account.
	if _, err := connectNoPIN(endpoint, phone); err == nil {
		t.Fatal("the computer let a device in through an account it is no longer on")
	}
	if len(srv.ActiveClients()) != 0 {
		t.Fatal("refused device still connected")
	}
	if _, err := connectNoPIN(endpoint, phone); !refused(err) {
		t.Fatalf("want ErrPINRequired once the computer is off the account, got %v", err)
	}
}
