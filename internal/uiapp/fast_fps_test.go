package uiapp

import (
	"testing"
	"time"
)

func TestFastFPS(t *testing.T) {
	for hz, want := range map[int]int{0: 60, 60: 60, 75: 60, 100: 120, 120: 120, 144: 144, 165: 144, 240: 144} {
		if got := fastFPS(hz); got != want {
			t.Errorf("%d Hz: %d, want %d", hz, got, want)
		}
	}
}

// Decoding is too slow only when it doesn't keep up with how fast the pictures come.
func TestDecodePace(t *testing.T) {
	for _, c := range []struct {
		fps      int
		decodeMs float64
		slow     bool
	}{{60, 9, false}, {120, 7, false}, {120, 8.2, true}, {144, 5, false}, {144, 6.8, true}} {
		var p decodePace
		slow, now := false, time.Now()
		for range 600 {
			now = now.Add(time.Second / time.Duration(c.fps))
			slow = p.note(now.Add(-time.Duration(c.decodeMs*float64(time.Millisecond))), now) || slow
		}
		if slow != c.slow {
			t.Errorf("%d a second, %v ms each: slow %v", c.fps, c.decodeMs, slow)
		}
	}
}
