package devicechain

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"
)

func newDevice(t *testing.T) *Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := DeviceSigner(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type chain struct {
	t    *testing.T
	acct string
	recs []Record
	st   *State
}

func (c *chain) append(signer *Signer, r Record) error {
	c.t.Helper()
	r.AccountID = c.acct
	r.Seq = uint64(len(c.recs)) + 1
	if len(c.recs) > 0 {
		r.Prev = c.recs[len(c.recs)-1].Hash()
	}
	r.TS = 1700000000 + int64(r.Seq)
	if err := signer.Sign(&r); err != nil {
		c.t.Fatal(err)
	}
	if err := c.st.Apply(r); err != nil {
		return err
	}
	c.recs = append(c.recs, r)
	return nil
}

func addRec(d *Signer, name string) Record {
	k := d.Keys()
	return Record{Op: OpAdd, DeviceID: d.ID, DeviceName: name, Platform: "ios", DeviceKeys: &k}
}

func newChain(t *testing.T, first *Signer, recovery *Signer) *chain {
	t.Helper()
	c := &chain{t: t, acct: "acct1", st: &State{AccountID: "acct1", Active: map[string]Device{}}}
	k, rk := first.Keys(), recovery.Keys()
	if err := c.append(first, Record{Op: OpGenesis, DeviceID: first.ID, DeviceName: "Mac", Platform: "mac", DeviceKeys: &k, Recovery: &rk}); err != nil {
		t.Fatalf("genesis: %v", err)
	}
	return c
}

func TestChainLifecycle(t *testing.T) {
	mac, phone, thief := newDevice(t), newDevice(t), newDevice(t)
	code := NewRecoveryCode()
	rec, err := RecoverySigner(code)
	if err != nil {
		t.Fatal(err)
	}
	c := newChain(t, mac, rec)

	// The Mac approves the phone.
	if err := c.append(mac, addRec(phone, "iPhone")); err != nil {
		t.Fatalf("add phone: %v", err)
	}
	// A device not on the account can't add another device.
	if err := c.append(thief, addRec(newDevice(t), "x")); err == nil {
		t.Fatal("a stranger added another device")
	}
	// The recovery code, typed differently, still signs.
	rec2, err := RecoverySigner(strings.ToLower(strings.ReplaceAll(code, "-", " ")))
	if err != nil || rec2.Keys() != rec.Keys() {
		t.Fatalf("recovery code did not normalize: %v", err)
	}
	other := newDevice(t)
	if err := c.append(rec2, addRec(other, "iPad")); err != nil {
		t.Fatalf("add with recovery: %v", err)
	}
	// The phone removes the iPad.
	if err := c.append(phone, Record{Op: OpRemove, DeviceID: other.ID}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	// The removed iPad can no longer sign.
	if err := c.append(other, addRec(thief, "x")); err == nil {
		t.Fatal("a removed device still signs")
	}
	// A new recovery key; the old one stops working.
	newRec, _ := RecoverySigner(NewRecoveryCode())
	nk := newRec.Keys()
	if err := c.append(mac, Record{Op: OpRecovery, Recovery: &nk}); err != nil {
		t.Fatalf("rotate recovery: %v", err)
	}
	if err := c.append(rec, addRec(thief, "x")); err == nil {
		t.Fatal("the old recovery key still signs")
	}

	st, err := Verify("acct1", c.recs)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if len(st.Active) != 2 || st.Active[mac.ID].Name != "Mac" || st.Active[phone.ID].Name != "iPhone" {
		t.Fatalf("active = %+v", st.Active)
	}
	if st.Seq != 5 || st.Head() != c.recs[4].Hash() || st.Genesis() != c.recs[0].Hash() {
		t.Fatalf("seq/head/genesis wrong")
	}
	if _, err := Verify("acct2", c.recs); err == nil {
		t.Fatal("chain verified for another account")
	}
}

func TestChainTampering(t *testing.T) {
	mac, phone := newDevice(t), newDevice(t)
	rec, _ := RecoverySigner(NewRecoveryCode())
	c := newChain(t, mac, rec)
	if err := c.append(mac, addRec(phone, "iPhone")); err != nil {
		t.Fatal(err)
	}

	// A changed name breaks the signature.
	bad := append([]Record(nil), c.recs...)
	bad[1].DeviceName = "Evil"
	if _, err := Verify("acct1", bad); err == nil {
		t.Fatal("tampered record verified")
	}
	// Each half of the hybrid signature is needed.
	for _, half := range []string{"ed", "ml"} {
		bad = append([]Record(nil), c.recs...)
		other := c.recs[0].Sig
		if half == "ed" {
			bad[1].Sig.Ed25519 = other.Ed25519
		} else {
			bad[1].Sig.MLDSA = other.MLDSA
		}
		if _, err := Verify("acct1", bad); err == nil {
			t.Fatalf("record verified with a wrong %s signature", half)
		}
	}
	// Out of order, or a dropped record.
	if _, err := Verify("acct1", []Record{c.recs[1]}); err == nil {
		t.Fatal("chain without genesis verified")
	}
	// A device ID that isn't its key's.
	imp := newDevice(t)
	r := addRec(imp, "x")
	r.DeviceID = phone.ID
	if err := c.append(mac, r); err == nil {
		t.Fatal("device ID not matching its key was accepted")
	}
}

func TestContinues(t *testing.T) {
	mac, phone, pad := newDevice(t), newDevice(t), newDevice(t)
	rec, _ := RecoverySigner(NewRecoveryCode())
	c := newChain(t, mac, rec)
	_ = c.append(mac, addRec(phone, "iPhone"))
	seen, _ := Verify("acct1", c.recs)
	gen, seq, head := seen.Genesis(), seen.Seq, seen.Head()

	_ = c.append(mac, Record{Op: OpRemove, DeviceID: phone.ID})
	now, _ := Verify("acct1", c.recs)
	if err := now.Continues(gen, seq, head); err != nil {
		t.Fatalf("a longer chain should continue: %v", err)
	}
	// Rolled back to before the removal: still continues from what was seen at seq 2, but a host that
	// saw seq 3 must refuse it.
	old, _ := Verify("acct1", c.recs[:2])
	if err := old.Continues(gen, now.Seq, now.Head()); err == nil {
		t.Fatal("rollback accepted")
	}
	// A fork: same genesis, a different record 2.
	fork := &chain{t: t, acct: "acct1", st: &State{AccountID: "acct1", Active: map[string]Device{}}, recs: nil}
	fork.recs = append(fork.recs, c.recs[0])
	fork.st, _ = Verify("acct1", fork.recs)
	_ = fork.append(mac, addRec(pad, "iPad"))
	if err := fork.st.Continues(gen, seq, head); err == nil {
		t.Fatal("fork accepted")
	}
	// Another account's genesis.
	other := newChain(t, newDevice(t), rec)
	if err := other.st.Continues(gen, 0, ""); err == nil {
		t.Fatal("another genesis accepted")
	}
}

func TestSignInMessageAndApprovalCode(t *testing.T) {
	d := newDevice(t)
	sig, err := d.SignMessage(SignInDomain, SignInMessage(d.ID, 1700000000))
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyMessage(d.Keys(), SignInDomain, SignInMessage(d.ID, 1700000000), sig); err != nil {
		t.Fatalf("VerifyMessage: %v", err)
	}
	if err := VerifyMessage(d.Keys(), SignInDomain, SignInMessage(d.ID, 1700000001), sig); err == nil {
		t.Fatal("signature verified for another message")
	}
	if err := VerifyMessage(d.Keys(), "other-domain", SignInMessage(d.ID, 1700000000), sig); err == nil {
		t.Fatal("signature verified under another domain")
	}
	c := ApprovalCode(d.Keys().Ed25519, "req1")
	if len(c) != 2 || c != ApprovalCode(d.Keys().Ed25519, "req1") {
		t.Fatalf("approval code %q", c)
	}
	if _, err := RecoverySigner("not-a-code"); err == nil {
		t.Fatal("bad recovery code accepted")
	}
}

// A device that signed in may add itself, signed with its own keys; then it signs like any other.
func TestSelfJoin(t *testing.T) {
	mac, laptop := newDevice(t), newDevice(t)
	rec, _ := RecoverySigner(NewRecoveryCode())
	c := newChain(t, mac, rec)
	if err := c.append(laptop, addRec(laptop, "MacBook")); err != nil {
		t.Fatalf("self-join: %v", err)
	}
	if err := c.append(laptop, addRec(laptop, "MacBook")); err == nil {
		t.Fatal("joined twice")
	}
	if err := c.append(laptop, Record{Op: OpRemove, DeviceID: mac.ID}); err != nil {
		t.Fatalf("a self-joined device signs: %v", err)
	}
	if _, err := Verify(c.acct, c.recs); err != nil {
		t.Fatal(err)
	}
}
