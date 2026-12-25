package accountsession

import (
	"testing"

	"anyremote/internal/devicechain"
)

// With a stolen way to sign in, someone merges the person's account into their own. The computer follows,
// and the devices it let in keep coming in whatever the thief signs, with the recovery code too.
func TestMergedIntoAStrangersAccount(t *testing.T) {
	svc := githubService(t)
	mac, phone, thief := newSession(t, "Mac"), newSession(t, "iPhone"), newSession(t, "thief")
	mac.Store.KeepAccess()
	if _, err := mac.GitHubSignIn(svc, "42", "v"); err != nil {
		t.Fatal(err)
	}
	mine, err := mac.CreateNew()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := phone.GitHubSignIn(svc, "42", "v"); err != nil {
		t.Fatal(err)
	}
	if _, err := mac.Status(); err != nil {
		t.Fatal(err)
	}
	id, thiefID := phone.Store.Identity(), thief.Store.Identity()
	if err := mac.Store.TrustAllowed(id.DeviceID, "iPhone", id.PublicKeyBase64()); err != nil {
		t.Fatal(err)
	}

	theirs, err := thief.Register(svc, "thief", "correct horse")
	if err != nil || theirs.RecoveryCode == "" {
		t.Fatalf("%+v %v", theirs, err)
	}
	if st, err := thief.LinkGitHub("42", "v"); err != nil || st.Merge == nil {
		t.Fatalf("no offer: %+v %v", st, err)
	}
	if _, err := thief.Merge(); err != nil {
		t.Fatal(err)
	}
	follow := func(what string) {
		t.Helper()
		if st, err := mac.Status(); err != nil || st.AccountID != theirs.AccountID || st.AccountID == mine.AccountID {
			t.Fatalf("%s: the computer is on %+v, %v", what, st, err)
		}
		if !mac.Store.IsTrusted(id.DeviceID, id.PublicKeyBase64()) {
			t.Fatalf("%s: the phone is locked out", what)
		}
		if mac.Store.IsTrusted(thiefID.DeviceID, thiefID.PublicKeyBase64()) {
			t.Fatalf("%s: the thief came in", what)
		}
	}
	follow("merged")
	if _, err := phone.Status(); err != nil {
		t.Fatal(err)
	}
	follow("the phone moved too")

	rec, err := devicechain.RecoverySigner(theirs.RecoveryCode)
	if err != nil {
		t.Fatal(err)
	}
	thief.mu.Lock()
	ctx, cancel := thief.ctx()
	err = thief.appendRecord(ctx, rec, devicechain.Record{Op: devicechain.OpRemove, DeviceID: id.DeviceID})
	cancel()
	thief.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	follow("removed with the thief's recovery code")
}

// The person merges two accounts of their own, on either device: whoever came in still does.
func TestOwnMergeKeepsDevices(t *testing.T) {
	for _, on := range []string{"computer", "phone"} {
		t.Run("on the "+on, func(t *testing.T) {
			svc := githubService(t)
			mac, phone := newSession(t, "Mac"), newSession(t, "iPhone")
			mac.Store.KeepAccess()
			keeps, moves := mac, phone
			if on == "phone" {
				keeps, moves = phone, mac
			}
			if _, err := keeps.Register(svc, "owner", "correct horse"); err != nil {
				t.Fatal(err)
			}
			if _, err := moves.GitHubSignIn(svc, "42", "v"); err != nil {
				t.Fatal(err)
			}
			if _, err := moves.CreateNew(); err != nil {
				t.Fatal(err)
			}
			// Allowed at the screen while on another account, from the local network.
			id := phone.Store.Identity()
			if err := mac.Store.TrustAllowed(id.DeviceID, "iPhone", id.PublicKeyBase64()); err != nil {
				t.Fatal(err)
			}
			if st, err := keeps.LinkGitHub("42", "v"); err != nil || st.Merge == nil {
				t.Fatalf("no offer: %+v %v", st, err)
			}
			if _, err := keeps.Merge(); err != nil {
				t.Fatal(err)
			}
			for _, s := range []*Session{moves, keeps, mac} {
				if _, err := s.Status(); err != nil {
					t.Fatal(err)
				}
			}
			if mac.Current().AccountID != phone.Current().AccountID {
				t.Fatal("not on one account")
			}
			if !mac.Store.IsAccountPeer(id.DeviceID, id.PublicKeyBase64()) {
				t.Fatal("the phone is locked out")
			}
		})
	}
}

// As above, and the person signs out at the computer and in again the way they always did, which is now the
// thief's account. A phone they allow after that stays in too.
func TestSignedInAgainToAStrangersAccount(t *testing.T) {
	svc := githubService(t)
	mac, phone, thief := newSession(t, "Mac"), newSession(t, "iPhone"), newSession(t, "thief")
	mac.Store.KeepAccess()
	if _, err := mac.GitHubSignIn(svc, "42", "v"); err != nil {
		t.Fatal(err)
	}
	if _, err := mac.CreateNew(); err != nil {
		t.Fatal(err)
	}
	theirs, err := thief.Register(svc, "thief", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if st, err := thief.LinkGitHub("42", "v"); err != nil || st.Merge == nil {
		t.Fatalf("no offer: %+v %v", st, err)
	}
	if _, err := thief.Merge(); err != nil {
		t.Fatal(err)
	}
	if err := mac.SignOut(); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Session{mac, phone} {
		if st, err := s.GitHubSignIn(svc, "42", "v"); err != nil || st.AccountID != theirs.AccountID {
			t.Fatalf("on %+v, %v", st, err)
		}
	}
	if _, err := mac.Status(); err != nil {
		t.Fatal(err)
	}
	id, thiefID := phone.Store.Identity(), thief.Store.Identity()
	if err := mac.Store.TrustAllowed(id.DeviceID, "iPhone", id.PublicKeyBase64()); err != nil {
		t.Fatal(err)
	}

	rec, err := devicechain.RecoverySigner(theirs.RecoveryCode)
	if err != nil {
		t.Fatal(err)
	}
	thief.mu.Lock()
	ctx, cancel := thief.ctx()
	err = thief.appendRecord(ctx, rec, devicechain.Record{Op: devicechain.OpRemove, DeviceID: id.DeviceID})
	cancel()
	thief.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if st, err := mac.Status(); err != nil || st.AccountID != theirs.AccountID {
		t.Fatalf("on %+v, %v", st, err)
	}
	if !mac.Store.IsTrusted(id.DeviceID, id.PublicKeyBase64()) {
		t.Fatal("the phone is locked out")
	}
	if mac.Store.IsTrusted(thiefID.DeviceID, thiefID.PublicKeyBase64()) {
		t.Fatal("the thief came in")
	}
}
