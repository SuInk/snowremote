package discovery

import (
	"testing"
	"time"
)

func TestSilentPeersAreAskedLessOften(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	var s silence
	if now.Before(s.until) {
		t.Fatal("a peer never asked must be asked")
	}
	for i, want := range []time.Duration{10 * time.Second, 20 * time.Second, 30 * time.Second, 30 * time.Second} {
		s = s.again(now)
		if got := s.until.Sub(now); got != want {
			t.Fatalf("after %d misses: %v, want %v", i+1, got, want)
		}
	}
}
