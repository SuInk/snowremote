package securechan

import (
	"errors"
	"testing"
)

func TestApprovalCode(t *testing.T) {
	tr := Transcript{ClientDeviceID: "a", ClientPublicKey: "b", ClientKex: "c", Nonce: "d", HostPublicKey: "e", HostKex: "f"}
	other := tr
	other.HostKex = "g"
	c, _ := NewCodeNonce()
	h, _ := NewCodeNonce()
	h2, _ := NewCodeNonce()
	commit, err := CodeCommit(tr, h)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckCodeCommit(tr, commit, h); err != nil {
		t.Fatal(err)
	}
	// The computer can't come up with another value later, nor use the commitment in another handshake.
	if err := CheckCodeCommit(tr, commit, h2); !errors.Is(err, ErrCodeCommit) {
		t.Fatalf("another value: %v", err)
	}
	if err := CheckCodeCommit(other, commit, h); !errors.Is(err, ErrCodeCommit) {
		t.Fatalf("another handshake: %v", err)
	}
	code, err := ApprovalCode(tr, c, h)
	if err != nil || len(code) != 6 {
		t.Fatalf("%q, %v", code, err)
	}
	if again, _ := ApprovalCode(tr, c, h); again != code {
		t.Fatal("not the same on both sides")
	}
	// Every part counts: over many values the code moves with each of them.
	for name, f := range map[string]func(n string) (string, error){
		"device's value":   func(n string) (string, error) { return ApprovalCode(tr, n, h) },
		"computer's value": func(n string) (string, error) { return ApprovalCode(tr, c, n) },
		"handshake": func(n string) (string, error) {
			x := tr
			x.Nonce = n
			return ApprovalCode(x, c, h)
		},
	} {
		seen := map[string]bool{}
		for range 50 {
			n, _ := NewCodeNonce()
			got, err := f(n)
			if err != nil {
				t.Fatal(err)
			}
			seen[got] = true
		}
		if len(seen) < 45 {
			t.Errorf("%s hardly changes the code: %d of 50", name, len(seen))
		}
	}
	for _, bad := range []string{"", "AAAA", "!"} {
		if _, err := ApprovalCode(tr, bad, h); err == nil {
			t.Errorf("took %q", bad)
		}
	}
}
