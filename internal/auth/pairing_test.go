package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPairingCodeFormat(t *testing.T) {
	s, err := LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	code := s.PIN()
	if len(code) != 9 || code[4] != '-' {
		t.Fatalf("code %q is not XXXX-XXXX", code)
	}
	for _, r := range NormalizePairingCode(code) {
		if !strings.ContainsRune(pairingAlphabet, r) {
			t.Fatalf("code %q has ambiguous symbol %q", code, r)
		}
	}
	if !s.CheckPairingCode(strings.ToLower(strings.ReplaceAll(code, "-", " "))) {
		t.Fatal("lower-case code with a space should match")
	}
	if NormalizePairingCode(" 7kqx-m29f ") != "7KQXM29F" || FormatPairingCode("7kqxm29f") != "7KQX-M29F" {
		t.Fatal("normalize/format mismatch")
	}
}

func TestPairingCodeExpires(t *testing.T) {
	s, _ := LoadOrCreateStore(t.TempDir(), "")
	clock := time.Now()
	s.now = func() time.Time { return clock }
	s.RotatePIN()
	first := s.PIN()
	clock = clock.Add(PairingCodeTTL + time.Second)
	if s.PIN() == first {
		t.Fatal("expired code was not replaced")
	}
	if s.CheckPairingCode(first) {
		t.Fatal("expired code still accepted")
	}
}

type testPeer struct {
	id, pub string
	priv    ed25519.PrivateKey
}

func newTestPeer(t *testing.T) testPeer {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(pub)
	return testPeer{id: hex.EncodeToString(sum[:8]), pub: base64.StdEncoding.EncodeToString(pub), priv: priv}
}

func (p testPeer) auth(t *testing.T, s *Store, code string) error {
	nonce, _ := NewChallengeNonce()
	raw, _ := base64.StdEncoding.DecodeString(nonce)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(p.priv, raw))
	return s.VerifyAndAuthenticate(p.id, "phone", p.pub, nonce, sig, code)
}

func TestPairingCodeIsOneTime(t *testing.T) {
	s, _ := LoadOrCreateStore(t.TempDir(), "")
	code := s.PIN()
	if err := newTestPeer(t).auth(t, s, code); err != nil {
		t.Fatalf("first pairing: %v", err)
	}
	if err := newTestPeer(t).auth(t, s, code); err == nil {
		t.Fatal("a used code paired a second device")
	}
}

func TestPairingLocksAfterFailures(t *testing.T) {
	s, _ := LoadOrCreateStore(t.TempDir(), "")
	clock := time.Now()
	s.now = func() time.Time { return clock }
	s.RotatePIN()
	code := s.PIN()
	p := newTestPeer(t)
	var err error
	for i := 0; i < PairingMaxFailures; i++ {
		err = p.auth(t, s, "WRONG-CODE")
	}
	if !errors.Is(err, ErrPairingLocked) {
		t.Fatalf("after %d failures got %v, want ErrPairingLocked", PairingMaxFailures, err)
	}
	if s.CheckPairingCode(code) {
		t.Fatal("code should rotate on lockout")
	}
	if err := p.auth(t, s, s.PIN()); !errors.Is(err, ErrPairingLocked) {
		t.Fatalf("pairing during lockout: %v", err)
	}
	clock = clock.Add(PairingLockout + time.Second)
	if err := p.auth(t, s, s.PIN()); err != nil {
		t.Fatalf("pairing after lockout: %v", err)
	}
}

func TestFixedPairingCodeStays(t *testing.T) {
	s, _ := LoadOrCreateStore(t.TempDir(), "654321")
	if s.PIN() != "654321" || !s.PINExpiresAt().IsZero() {
		t.Fatalf("fixed code changed: %q", s.PIN())
	}
	if err := newTestPeer(t).auth(t, s, "654321"); err != nil {
		t.Fatal(err)
	}
	if s.PIN() != "654321" {
		t.Fatal("fixed code rotated after pairing")
	}
}

// The paired devices live in a map; a list drawn from them every frame must not reshuffle.
func TestTrustedPeersKeepOrder(t *testing.T) {
	s, _ := LoadOrCreateStore(t.TempDir(), "")
	s.peers = map[string]TrustedPeer{
		"c": {DeviceID: "c", PairedAt: 100},
		"a": {DeviceID: "a", PairedAt: 300},
		"e": {DeviceID: "e", PairedAt: 200},
		"b": {DeviceID: "b", PairedAt: 200},
		"d": {DeviceID: "d", PairedAt: 300},
	}
	want := "a d b e c" // latest pairing first, then by device ID
	for range 50 {
		var ids []string
		for _, p := range s.TrustedPeers() {
			ids = append(ids, p.DeviceID)
		}
		if got := strings.Join(ids, " "); got != want {
			t.Fatalf("order %q, want %q", got, want)
		}
	}
}
