package auth

import (
	"testing"
	"time"

	"anyremote/internal/devicechain"
)

// movedChain is an account's chain kept by its signers, with the recovery key at hand.
type movedChain struct {
	t    *testing.T
	st   *devicechain.State
	recs []devicechain.Record
	rec  *devicechain.Signer
}

func (c *movedChain) add(by *devicechain.Signer, r devicechain.Record) {
	c.t.Helper()
	r, err := c.st.Next(by, r, time.Now().Unix())
	if err == nil {
		err = c.st.Apply(r)
	}
	if err != nil {
		c.t.Fatal(err)
	}
	c.recs = append(c.recs, r)
}

func (c *movedChain) join(d *Store) {
	s, _ := devicechain.DeviceSigner(d.Identity().PrivateKey)
	k := s.Keys()
	c.add(s, devicechain.Record{Op: devicechain.OpAdd, DeviceID: s.ID, DeviceKeys: &k})
}

func (c *movedChain) recovery(by *devicechain.Signer) {
	c.rec, _ = devicechain.RecoverySigner(devicechain.NewRecoveryCode())
	k := c.rec.Keys()
	c.add(by, devicechain.Record{Op: devicechain.OpRecovery, Recovery: &k})
}

func (c *movedChain) remove(by *devicechain.Signer, d *Store) {
	c.add(by, devicechain.Record{Op: devicechain.OpRemove, DeviceID: d.Identity().DeviceID})
}

// The computer finds itself on another account without the person having signed out: merged into it, or
// the account lost and signed in to again. Its recovery key counts only when set by one let in here.
func TestMovedToAnotherAccount(t *testing.T) {
	for _, way := range []string{"merged", "lost"} {
		for _, owner := range []string{"stranger", "phone", "computer"} {
			t.Run(way+", made by the "+owner, func(t *testing.T) {
				store := func() *Store { s, _ := LoadOrCreateStore(t.TempDir(), ""); return s }
				dir := t.TempDir()
				host, _ := LoadOrCreateStore(dir, "")
				host.KeepAccess()
				phone, old, thief := store(), store(), store()
				if err := host.SetAccountChain("mine", chainFor(t, "mine", host, phone, old)); err != nil {
					t.Fatal(err)
				}
				if err := host.TrustAllowed(phone.Identity().DeviceID, "phone", phone.Identity().PublicKeyBase64()); err != nil {
					t.Fatal(err)
				}
				if way == "lost" {
					host.LoseAccountChain()
				}
				signer := func(d *Store) *devicechain.Signer {
					s, _ := devicechain.DeviceSigner(d.Identity().PrivateKey)
					return s
				}
				is := func(what string, d *Store, want bool) {
					t.Helper()
					if host.IsTrusted(d.Identity().DeviceID, d.Identity().PublicKeyBase64()) != want {
						t.Fatalf("%s: want in %v", what, want)
					}
				}

				c := &movedChain{t: t, st: devicechain.NewState("other")}
				c.rec, _ = devicechain.RecoverySigner(devicechain.NewRecoveryCode())
				first := map[string]*Store{"stranger": thief, "phone": phone, "computer": host}[owner]
				fs, rk := signer(first), c.rec.Keys()
				fk := fs.Keys()
				c.add(fs, devicechain.Record{Op: devicechain.OpGenesis, DeviceID: fs.ID, DeviceKeys: &fk, Recovery: &rk})
				for _, d := range []*Store{thief, host, phone, old} {
					if d != first {
						c.join(d)
					}
				}
				sync := func() {
					t.Helper()
					if err := host.SetAccountChain("other", c.recs); err != nil {
						t.Fatal(err)
					}
				}
				sync()
				is("moved: the phone", phone, true)
				is("moved: the old one", old, true)
				is("moved: the stranger", thief, false)

				c.remove(signer(thief), phone)
				c.join(phone)
				sync()
				is("the stranger's device removed it", phone, true)

				c.remove(c.rec, phone)
				sync()
				is("the recovery key removed it", phone, owner == "stranger")
				if owner != "stranger" {
					// Its holder's word counts, so the phone is out; that is all this case is about.
					is("the recovery key removed it, others", old, true)
					return
				}
				c.join(phone)
				c.recovery(signer(thief))
				c.remove(c.rec, phone)
				c.join(phone)
				sync()
				is("the stranger's next recovery key", phone, true)

				// One let in here takes the recovery key over: it counts from then on, also after a restart.
				c.recovery(signer(phone))
				sync()
				host, _ = LoadOrCreateStore(dir, "")
				host.KeepAccess()
				c.remove(c.rec, old)
				sync()
				is("the person's own recovery key", old, false)
				is("the phone, still", phone, true)
			})
		}
	}
}

// The person signs out at the computer and in to an account again. Whose account that is isn't known (a
// stolen way to sign in may have been moved to a stranger's), so its recovery key counts only when set by
// this computer or one let in here by then.
func TestRecoveryKeyOfAnAccountJoined(t *testing.T) {
	for _, tc := range []struct {
		name   string
		counts bool
	}{{"stranger", false}, {"phone not allowed yet", false}, {"phone allowed before", true}, {"computer", true}} {
		t.Run("made by the "+tc.name, func(t *testing.T) {
			store := func() *Store { s, _ := LoadOrCreateStore(t.TempDir(), ""); return s }
			dir := t.TempDir()
			host, _ := LoadOrCreateStore(dir, "")
			host.KeepAccess()
			phone, old, thief := store(), store(), store()
			signer := func(d *Store) *devicechain.Signer {
				s, _ := devicechain.DeviceSigner(d.Identity().PrivateKey)
				return s
			}
			allow := func(d *Store) {
				t.Helper()
				if err := host.TrustAllowed(d.Identity().DeviceID, "x", d.Identity().PublicKeyBase64()); err != nil {
					t.Fatal(err)
				}
			}
			is := func(what string, d *Store, want bool) {
				t.Helper()
				if host.IsTrusted(d.Identity().DeviceID, d.Identity().PublicKeyBase64()) != want {
					t.Fatalf("%s: want in %v", what, want)
				}
			}
			if err := host.SetAccountChain("mine", chainFor(t, "mine", host, phone, old)); err != nil {
				t.Fatal(err)
			}
			host.ClearAccountChain()

			first := phone
			switch tc.name {
			case "stranger":
				first = thief
			case "computer":
				first = host
			case "phone allowed before":
				allow(phone)
			}
			c := &movedChain{t: t, st: devicechain.NewState("other")}
			c.rec, _ = devicechain.RecoverySigner(devicechain.NewRecoveryCode())
			fs, rk := signer(first), c.rec.Keys()
			fk := fs.Keys()
			c.add(fs, devicechain.Record{Op: devicechain.OpGenesis, DeviceID: fs.ID, DeviceKeys: &fk, Recovery: &rk})
			for _, d := range []*Store{thief, host, phone, old} {
				if d != first {
					c.join(d)
				}
			}
			sync := func() {
				t.Helper()
				if err := host.SetAccountChain("other", c.recs); err != nil {
					t.Fatal(err)
				}
			}
			sync()
			is("joined: the stranger", thief, false)
			allow(phone)
			allow(old)
			host, _ = LoadOrCreateStore(dir, "")
			host.KeepAccess()

			c.remove(c.rec, old)
			sync()
			is("the recovery key removed it", old, !tc.counts)
			is("the phone", phone, true)

			// One let in here makes a new recovery code: that one counts.
			c.recovery(signer(phone))
			c.join(old)
			sync()
			allow(old)
			sync()
			is("allowed again", old, true)
			c.remove(c.rec, old)
			sync()
			is("the person's own recovery key", old, false)
			is("the phone, still", phone, true)
		})
	}
}
