package accountsession

import "testing"

func TestRestoreMigratesOnlyOfficialService(t *testing.T) {
	for _, tc := range []struct{ from, want string }{
		{"https://anyremote.0oq.net", "https://snowremote.com"},
		{"https://ANYREMOTE.0oq.net/", "https://snowremote.com"},
		{"https://anyremote.0oq.net/custom", "https://anyremote.0oq.net/custom"},
		{"https://anyremote.0oq.net.example.org", "https://anyremote.0oq.net.example.org"},
		{"https://account.example.org:8080/", "https://account.example.org:8080/"},
	} {
		var s Session
		saved := Saved{ServiceURL: tc.from, AccountID: "test", RefreshToken: "test-token"}
		if err := s.Restore(saved); err != nil {
			t.Fatal(err)
		}
		saved.ServiceURL = tc.want
		if got := s.Current(); got == nil || *got != saved {
			t.Errorf("restored session for %q should only change its service to %q", tc.from, tc.want)
		}
	}
}
