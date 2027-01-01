package auth

import (
	"testing"
	"time"

	"anyremote/internal/devicechain"
)

// Taking a device off the account shuts it out also where it had been allowed by hand before, but not
// one let in again afterwards.
func TestRemovedDeviceIsForgotten(t *testing.T) {
	host, _ := LoadOrCreateStore(t.TempDir(), "")
	phone, _ := LoadOrCreateStore(t.TempDir(), "")
	stranger, _ := LoadOrCreateStore(t.TempDir(), "")
	pid, pk := phone.Identity().DeviceID, phone.Identity().PublicKeyBase64()
	host.KeepAccess()
	recs := chainFor(t, "a", host, phone)
	if err := host.SetAccountChain("a", recs); err != nil {
		t.Fatal(err)
	}
	for _, d := range []*Store{phone, stranger} {
		if err := host.TrustAllowed(d.Identity().DeviceID, "x", d.Identity().PublicKeyBase64()); err != nil {
			t.Fatal(err)
		}
	}
	st, err := devicechain.Verify("a", recs)
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := devicechain.DeviceSigner(host.Identity().PrivateKey)
	r, err := st.Next(signer, devicechain.Record{Op: devicechain.OpRemove, DeviceID: pid}, time.Now().Unix()+1<<30) // the time is only what the signer wrote
	if err != nil {
		t.Fatal(err)
	}
	if grew, err := host.ExtendAccountChain([]devicechain.Record{r}); !grew || err != nil {
		t.Fatal(grew, err)
	}
	if host.IsTrusted(pid, pk) || host.IsAllowedPeer(pid, pk) {
		t.Fatal("still trusted after it was removed")
	}
	if !host.IsAllowedPeer(stranger.Identity().DeviceID, stranger.Identity().PublicKeyBase64()) {
		t.Fatal("forgot a device that wasn't on the account")
	}
	if err := host.TrustAllowed(pid, "x", pk); err != nil {
		t.Fatal(err)
	}
	if err := host.SetAccountChain("a", append(recs, r)); err != nil {
		t.Fatal(err)
	}
	if !host.IsAllowedPeer(pid, pk) {
		t.Fatal("allowed again after the removal, but forgotten")
	}
}

func TestHostKeys(t *testing.T) {
	dir := t.TempDir()
	s, _ := LoadOrCreateStore(dir, "")
	if !s.HostKeyMatches("0123456789abcdef", "k1") {
		t.Fatal("refused a computer never seen")
	}
	s.PinHostKey("0123456789abcdef", "k1")
	s.PinHostKey("0123456789abcdef", "k2") // the first one stays
	again, _ := LoadOrCreateStore(dir, "")
	if !again.HostKeyMatches("0123456789abcdef", "k1") || again.HostKeyMatches("0123456789abcdef", "k2") {
		t.Fatal("the key isn't kept")
	}
	s.SetGroupHosts(map[string]string{"0123456789abcdef": "k2"})
	if s.HostKeyMatches("0123456789abcdef", "k2") {
		t.Fatal("directory overrode local pin")
	}

	// On the account's chain, the chain says which key.
	host, _ := LoadOrCreateStore(t.TempDir(), "")
	if err := s.SetAccountChain("a", chainFor(t, "a", s, host)); err != nil {
		t.Fatal(err)
	}
	if id := host.Identity(); !s.HostKeyMatches(id.DeviceID, id.PublicKeyBase64()) || s.HostKeyMatches(id.DeviceID, "k1") {
		t.Fatal("the account's key doesn't count")
	}
}

func TestForgetHost(t *testing.T) {
	dir := t.TempDir()
	s, err := LoadOrCreateStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	s.PinHostKey("studio", "key1")
	s.PinHostKey("other", "key2")
	if err := s.SaveUnlockCredential("studio", "Studio", "example-only", false); err != nil {
		t.Fatal(err)
	}
	if err := s.ForgetHost("studio"); err != nil {
		t.Fatal(err)
	}
	s, err = LoadOrCreateStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.KnownHostKey("studio"); ok || len(s.ListSavedUnlockHosts()) != 0 {
		t.Fatal("forgotten data returned")
	}
	if key, ok := s.KnownHostKey("other"); !ok || key != "key2" {
		t.Fatal("other pin lost")
	}
}

func TestPinnedHostAccountNameFallback(t *testing.T) {
	dir := t.TempDir()
	s, err := LoadOrCreateStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	s.PinHostKey("studio", "key1")
	s.PinHostKey("other", "key2")
	s.access = &accountAccess{AccountID: "example", Devices: map[string]accountDevice{
		"studio":   {Key: "key1", Name: "Studio"},
		"other":    {Key: "mismatch", Name: "Wrong"},
		"unpaired": {Key: "key3", Name: "Third"},
	}}
	s.keepsAccess = true
	s.saveAccessLocked()
	uiStore, err := LoadOrCreateStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	pins := uiStore.PinnedHosts()
	if len(pins) != 2 || pins["studio"] != "Studio" || pins["other"] != "" || uiStore.access != nil {
		t.Fatalf("unexpected display names: %v", pins)
	}
}

func TestAuthenticatedHostName(t *testing.T) {
	dir := t.TempDir()
	load := func() *Store {
		t.Helper()
		s, err := LoadOrCreateStore(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := load()
	s.PinHostKey("studio", "key1")
	s.PinAuthenticatedHost("studio", "key1", "Studio")
	s.PinAuthenticatedHost("studio", "other-key", "Other")
	s.PinAuthenticatedHost("studio", "key1", "")
	s = load()
	if got := s.PinnedHosts()["studio"]; got != "Studio" {
		t.Fatalf("restored name %q", got)
	}
	s.PinAuthenticatedHost("studio", "key1", "New Studio")
	if got := load().PinnedHosts()["studio"]; got != "New Studio" {
		t.Fatalf("renamed host %q", got)
	}
	if err := s.ForgetHost("studio"); err != nil {
		t.Fatal(err)
	}
	s = load()
	s.PinHostKey("studio", "key1")
	if got := s.PinnedHosts()["studio"]; got != "" {
		t.Fatal("forgotten name returned")
	}
}
