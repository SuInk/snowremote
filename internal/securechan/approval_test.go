package securechan

import (
	"errors"
	"testing"
)

func TestApprovalCode(t *testing.T) {
	phone, host := store(t), store(t)
	client, server, err := pair(t, phone, host)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := pair(t, phone, host)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := NewCodeNonce()
	h, _ := NewCodeNonce()
	h2, _ := NewCodeNonce()
	commit, err := server.CodeCommit(h)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.CheckCodeCommit(commit, h); err != nil {
		t.Fatal(err)
	}
	// The computer can't come up with another value later, nor use the commitment in another handshake.
	if err := client.CheckCodeCommit(commit, h2); !errors.Is(err, ErrCodeCommit) {
		t.Fatalf("another value: %v", err)
	}
	if err := other.CheckCodeCommit(commit, h); !errors.Is(err, ErrCodeCommit) {
		t.Fatalf("another handshake: %v", err)
	}
	code, err := server.ApprovalCode(c, h)
	if err != nil || len(code) != 6 {
		t.Fatalf("%q, %v", code, err)
	}
	if again, _ := client.ApprovalCode(c, h); again != code {
		t.Fatal("not the same on both sides")
	}
	// Every part counts: over many values the code moves with each of them.
	for name, f := range map[string]func(n string) (string, error){
		"device's value":   func(n string) (string, error) { return client.ApprovalCode(n, h) },
		"computer's value": func(n string) (string, error) { return client.ApprovalCode(c, n) },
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
		if _, err := client.ApprovalCode(bad, h); err == nil {
			t.Errorf("took %q", bad)
		}
	}
}

func TestApprovalCodeAlternateBrandCompat(t *testing.T) {
	phone, host := store(t), store(t)
	client, server, err := pair(t, phone, host)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := NewCodeNonce()
	h, _ := NewCodeNonce()
	h2, _ := NewCodeNonce()

	altCommit, err := server.codeCommitWith(altApprovalCommitLabel, h)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.CheckCodeCommit(altCommit, h); err != nil {
		t.Fatalf("alternate brand commit rejected: %v", err)
	}
	if err := client.CheckCodeCommit(altCommit, h2); !errors.Is(err, ErrCodeCommit) {
		t.Fatalf("tampered nonce should fail: %v", err)
	}
	server.approvalAlt = true
	wantCode, err := server.ApprovalCode(c, h)
	if err != nil {
		t.Fatal(err)
	}
	gotCode, err := client.ApprovalCode(c, h)
	if err != nil {
		t.Fatal(err)
	}
	if gotCode != wantCode {
		t.Fatalf("approval code mismatch: got %q want %q", gotCode, wantCode)
	}
}
