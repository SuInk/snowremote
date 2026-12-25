package accountsession

import (
	"testing"

	"anyremote/internal/auth"
	"anyremote/internal/devicechain"
)

// Another device can take a computer off the account; the devices it let in still come in, unlike when
// the person signs out on it. Told apart for the computer's host too (OnLeft).
func TestLostIsNotLeft(t *testing.T) {
	svc := githubService(t)
	mac, phone, thief := newSession(t, "Mac"), newSession(t, "iPhone"), newSession(t, "thief")
	mac.Store.KeepAccess()
	left := 0
	mac.OnLeft = func() { left++ }
	if _, err := mac.Register(svc, "owner", "correct horse"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Session{phone, thief} {
		if _, err := s.SignIn(svc, "owner", "correct horse"); err != nil {
			t.Fatal(err)
		}
	}
	id := phone.Store.Identity()
	if _, err := mac.Status(); err != nil {
		t.Fatal(err)
	}
	if err := mac.Store.TrustAllowed(id.DeviceID, "iPhone", id.PublicKeyBase64()); err != nil {
		t.Fatal(err)
	}
	in := func(what string, st *auth.Store, want bool) {
		t.Helper()
		if st.IsAccountPeer(id.DeviceID, id.PublicKeyBase64()) != want {
			t.Fatalf("%s: want in %v", what, want)
		}
	}
	in("allowed", mac.Store, true)
	for _, d := range []*Session{phone, mac} {
		if err := thief.RemoveDevice(d.Store.Identity().DeviceID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := mac.Status(); err == nil || mac.SignedIn() {
		t.Fatalf("still signed in: %v", err)
	}
	if left != 0 {
		t.Fatal("taken for signing out here")
	}
	in("removed by the stranger", mac.Store, true)
	if _, err := mac.SignIn(svc, "owner", "correct horse"); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatal("signing in again taken for leaving")
	}
	in("signed in again", mac.Store, true)
	_, recs := mac.Store.AccountChain()
	if _, err := devicechain.Verify(mac.Current().AccountID, recs); err != nil {
		t.Fatal(err)
	}
	if err := mac.SignOut(); err != nil {
		t.Fatal(err)
	}
	if left == 0 {
		t.Fatal("signing out not told")
	}
	in("signed out here", mac.Store, false)
}
