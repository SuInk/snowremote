package auth

import "testing"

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
}
