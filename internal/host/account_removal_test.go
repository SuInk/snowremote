package host_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/devicechain"
	"anyremote/internal/host"
	"anyremote/internal/testutil/legacychain"
)

// removal is a computer with a phone allowed at its screen, an old phone from before computers asked,
// a tablet of the person's (allowed too), and a stranger who signed in to the account.
type removal struct {
	t                         *testing.T
	dir, ep                   string
	srv                       *host.Server
	acct                      *chain
	self                      *auth.Store
	phone, old, tablet, thief *auth.Store
}

func newRemoval(t *testing.T, lan bool) *removal {
	t.Helper()
	r := &removal{t: t, dir: t.TempDir(), phone: newStore(t), old: newStore(t), tablet: newStore(t), thief: newStore(t)}
	var err error
	if r.self, err = auth.LoadOrCreateStore(r.dir, ""); err != nil {
		t.Fatal(err)
	}
	r.acct = newChain(t, "a", r.self)
	r.acct.add(signerOf(t, r.old), r.old)
	raw, _ := json.Marshal(map[string]any{"account_id": "a", "records": r.acct.records()})
	if err := os.WriteFile(filepath.Join(r.dir, "account_chain.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	r.start(lan)
	for _, d := range []*auth.Store{r.phone, r.tablet, r.thief} {
		r.acct.add(signerOf(t, d), d)
	}
	r.sync()
	r.srv.SetPairingApprover(func(context.Context, host.PairingRequest) bool { return true })
	for _, d := range []*auth.Store{r.phone, r.tablet} {
		if err := ask(r.ep, d); err != nil {
			t.Fatal(err)
		}
	}
	r.srv.SetPairingApprover(nil)
	return r
}

func (r *removal) start(lan bool) {
	r.srv, r.ep = startTestHost(r.t, r.dir)
	r.srv.SetAccess(true, false)
	r.srv.SetAccountOnly(true)
	r.srv.SetLANAsking(lan)
}

// sync hands the computer the chain as the account service has it.
func (r *removal) sync() {
	r.t.Helper()
	if err := r.srv.SetAccountChain("a", r.acct.records()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *removal) in(what string, d *auth.Store) {
	r.t.Helper()
	if err := plain(r.ep, d); err != nil {
		r.t.Fatalf("%s: locked out: %v", what, err)
	}
}

func (r *removal) out(what string, d *auth.Store) {
	r.t.Helper()
	if err := plain(r.ep, d); err == nil {
		r.t.Fatalf("%s: came in", what)
	}
}

func bothLAN(t *testing.T, f func(t *testing.T, lan bool)) {
	for name, lan := range map[string]bool{"asking on the LAN": true, "not asking": false} {
		t.Run(name, func(t *testing.T) { f(t, lan) })
	}
}

func TestStrangerCannotRemoveDevices(t *testing.T) {
	bothLAN(t, func(t *testing.T, lan bool) {
		r := newRemoval(t, lan)
		thief := signerOf(t, r.thief)
		r.in("before", r.phone)
		cli, err := connectNoPIN(r.ep, r.phone)
		if err != nil {
			t.Fatal(err)
		}
		defer cli.Close()
		for _, d := range []*auth.Store{r.phone, r.old, r.tablet} {
			r.acct.remove(thief, d)
		}
		r.sync()
		time.Sleep(50 * time.Millisecond)
		if len(r.srv.ActiveClients()) != 1 {
			t.Fatal("the stranger ended a connection")
		}
		r.in("allowed", r.phone)
		r.in("from before", r.old)
		r.out("an unrelated stranger", newStore(t))

		// Coming back, being vouched for or changing the recovery key gives the stranger's word no weight.
		r.acct.add(signerOf(t, r.phone), r.phone)
		r.acct.remove(thief, r.phone)
		r.acct.add(thief, r.tablet)
		r.acct.add(signerOf(t, r.old), r.old)
		r.acct.remove(signerOf(t, r.thief), r.thief)
		r.acct.add(signerOf(t, r.thief), r.thief)
		rec := legacychain.Signer()
		k := rec.Keys()
		r.acct.append(thief, devicechain.Record{Op: devicechain.OpRecovery, Recovery: &k})
		r.acct.remove(rec, r.old)
		r.acct.remove(rec, r.tablet)
		r.sync()
		for _, d := range []*auth.Store{r.phone, r.old, r.tablet} {
			r.in("after more tricks", d)
		}

		// The same after a restart, and they can still be removed at the computer, for good.
		_ = r.srv.Shutdown()
		r.start(lan)
		r.in("restarted", r.phone)
		r.in("restarted, from before", r.old)
		listed := false
		for _, p := range r.srv.TrustedPeers() {
			listed = listed || p.DeviceID == r.old.Identity().DeviceID
		}
		if !listed {
			t.Fatal("still comes in, but isn't listed to be removed")
		}
		r.srv.RemoveTrustedPeer(r.old.Identity().DeviceID)
		r.srv.RemoveTrustedPeer(r.phone.Identity().DeviceID)
		r.sync()
		r.out("removed at the computer", r.old)
		r.out("removed at the computer, allowed before", r.phone)
		r.in("the other one", r.tablet)
	})
}

func TestOwnRemovalCounts(t *testing.T) {
	bothLAN(t, func(t *testing.T, lan bool) {
		for _, by := range []string{"tablet", "computer", "recovery"} {
			r := newRemoval(t, lan)
			signer := map[string]*devicechain.Signer{"tablet": signerOf(t, r.tablet), "computer": signerOf(t, r.self), "recovery": r.acct.rec}[by]
			cli, err := connectNoPIN(r.ep, r.phone)
			if err != nil {
				t.Fatal(err)
			}
			r.acct.remove(signer, r.phone)
			r.acct.remove(signer, r.old)
			r.sync()
			waitUntil(t, "the lost phone to be dropped", func() bool { return len(r.srv.ActiveClients()) == 0 })
			cli.Close()
			r.out(by, r.phone)
			r.out(by, r.old)
			// It stays so when the one who removed them is gone itself, and after a restart.
			if by != "computer" {
				r.acct.remove(signerOf(t, r.self), r.tablet)
				r.sync()
			}
			r.acct.add(signerOf(t, r.old), r.old)
			r.sync()
			_ = r.srv.Shutdown()
			r.start(lan)
			r.sync()
			r.out(by+", later", r.phone)
			r.in(by+", signed in again after restart", r.old)
		}
	})
}

// A new sign-in must reach the computer through the service. An old session or
// a phone's own claim that it signed in again is not enough.
func TestAccountSignInAgainWithoutApproval(t *testing.T) {
	for _, by := range []string{"sign out", "kicked out"} {
		t.Run(by, func(t *testing.T) {
			r := newRemoval(t, true)
			signer := signerOf(t, r.phone)
			if by == "kicked out" {
				signer = signerOf(t, r.tablet)
			}
			cli, err := connectNoPIN(r.ep, r.phone)
			if err != nil {
				t.Fatal(err)
			}
			defer cli.Close()
			r.acct.remove(signer, r.phone)
			r.sync()
			waitUntil(t, "the old session to close", func() bool { return len(r.srv.ActiveClients()) == 0 })
			r.out("signed out", r.phone)

			r.acct.add(signerOf(t, r.phone), r.phone)
			if err := r.phone.SetAccountChain("a", r.acct.records()); err != nil {
				t.Fatal(err)
			}
			r.out("not confirmed by the service", r.phone)
			records := r.acct.records()
			r.srv.SetChainRefresh(func() {
				if err := r.srv.SetAccountChain("a", records); err != nil {
					t.Error(err)
				}
			})
			r.srv.SetPairingApprover(func(context.Context, host.PairingRequest) bool {
				t.Error("asked for approval after sign-in")
				return false
			})
			if err := ask(r.ep, r.phone); err != nil {
				t.Fatalf("signed in again: %v", err)
			}
			r.acct.remove(signer, r.phone)
			r.sync()
			r.out("removed again", r.phone)
		})
	}
}

// A removal dated in the future counts once, even when a single refresh also
// delivers the subsequent sign-in.
func TestSignInAgainInSameRefresh(t *testing.T) {
	r := newRemoval(t, true)
	rec, err := r.acct.st.Next(signerOf(t, r.tablet), devicechain.Record{Op: devicechain.OpRemove, DeviceID: r.phone.Identity().DeviceID}, time.Now().AddDate(50, 0, 0).Unix())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.acct.st.Apply(rec); err != nil {
		t.Fatal(err)
	}
	r.acct.recs = append(r.acct.recs, rec)
	r.acct.add(signerOf(t, r.phone), r.phone)
	r.sync()
	r.in("signed in again", r.phone)
	for i := 0; i < 2; i++ {
		d := newStore(t)
		r.acct.add(signerOf(t, d), d)
		r.sync()
		r.in("allowed again", r.phone)
	}
	_ = r.srv.Shutdown()
	r.start(true)
	r.sync()
	r.in("allowed again, restarted", r.phone)
}

// The account service no longer knows this computer (a stranger removed it, or deleted the account):
// devices let in stay in, others can't ask through it. Signing out here is another matter.
func TestAccountLostKeepsDevices(t *testing.T) {
	bothLAN(t, func(t *testing.T, lan bool) {
		r := newRemoval(t, lan)
		r.srv.LoseAccountChain()
		r.in("allowed", r.phone)
		r.in("from before", r.old)
		r.out("an unrelated stranger", newStore(t))
		_ = r.srv.Shutdown()
		r.start(lan)
		r.in("restarted", r.old)
		// Back on the account, after what the stranger did.
		r.acct.remove(signerOf(t, r.thief), r.old)
		r.acct.remove(signerOf(t, r.thief), r.self)
		r.acct.add(signerOf(t, r.self), r.self)
		r.sync()
		r.in("signed in again", r.old)
		r.in("signed in again, allowed", r.phone)
		// The account was merged into another one.
		b := newChain(t, "b", r.thief)
		b.add(signerOf(t, r.self), r.self)
		if err := r.srv.SetAccountChain("b", b.records()); err != nil {
			t.Fatal(err)
		}
		r.in("another account", r.old)
		r.out("an unrelated stranger", newStore(t))

		r.srv.ClearAccountChain()
		r.out("signed out here", r.old)
		// Connecting automatically through the account never creates a
		// separate LAN grant, even if the client offered to ask for one.
		r.out("signed out here, no independent approval", r.phone)
	})
}

// A computer that an allowed device took off the account lets nobody in through it.
func TestComputerRemovedByOwnDevice(t *testing.T) {
	r := newRemoval(t, false)
	r.acct.remove(signerOf(t, r.tablet), r.self)
	if err := r.tablet.SetAccountChain("a", r.acct.records()); err != nil {
		t.Fatal(err)
	}
	if cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: r.ep, Store: r.tablet, ForceTCP: true}); err == nil {
		cli.Close()
	}
	r.out("from before", r.old)
	r.out("allowed", r.phone)
}
