package accountsession

import (
	"testing"

	"anyremote/internal/account"
)

// Two accounts made by mistake: binding the phone's way on the Mac offers to merge them, and the phone
// moves over by itself the next time it reads its account.
func TestMergeThenDelete(t *testing.T) {
	svc := githubService(t)
	mac, phone := newSession(t, "Mac"), newSession(t, "iPhone")
	first, err := mac.Register(svc, "owner", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := phone.GitHubSignIn(svc, "42", "v"); st.NewWay == nil {
		t.Fatal("not asked")
	}
	second, err := phone.CreateNew()
	if err != nil || second.AccountID == first.AccountID {
		t.Fatalf("%+v %v", second, err)
	}

	if _, err := mac.Merge(); err == nil {
		t.Fatal("merged with nothing offered")
	}
	st, err := mac.LinkGitHub("42", "v")
	if err != nil || st.Merge == nil || st.Merge.Ticket != "" || st.Merge.Provider != "github" || len(st.Merge.Devices) != 1 || len(st.Identities) != 1 {
		t.Fatalf("no offer: %+v %v", st, err)
	}
	st, err = mac.Merge()
	if err != nil || st.Merge != nil || len(st.Identities) != 2 || st.AccountID != first.AccountID {
		t.Fatalf("Merge: %+v %v", st, err)
	}

	st, err = phone.Status()
	if err != nil || st.AccountID != first.AccountID || st.DeviceStatus != account.StatusActive || len(st.Devices) != 2 || st.Provider != "github" {
		t.Fatalf("the phone after the merge: %+v %v", st, err)
	}
	if acct, _ := phone.Store.AccountChain(); acct != first.AccountID || phone.Current().AccountID != first.AccountID {
		t.Fatalf("the phone still trusts %q", acct)
	}

	if err := phone.DeleteAccount(); err != nil || phone.SignedIn() {
		t.Fatalf("DeleteAccount: %v", err)
	}
	if acct, _ := phone.Store.AccountChain(); acct != "" {
		t.Fatal("the deleted account's devices are still trusted")
	}
	if _, err := mac.Status(); err == nil || mac.SignedIn() {
		t.Fatalf("the Mac is still signed in: %v", err)
	}
	if st, err := mac.GitHubSignIn(svc, "42", "v"); err != nil || st.NewWay == nil {
		t.Fatalf("GitHub still has an account: %+v %v", st, err)
	}
}
