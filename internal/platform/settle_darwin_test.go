package platform

import (
	"testing"
	"time"
)

// Quitting must not get slower when no phone's screen was shown: there is nothing to settle, before
// the native library is there and after, however often it is asked.
func TestSettleDisplaysIdle(t *testing.T) {
	began := time.Now()
	SettleDisplays()
	if _, err := NewProvider(); err != nil {
		t.Skip(err)
	}
	loaded := time.Now()
	SettleDisplays()
	SettleDisplays()
	if d := time.Since(loaded); d > time.Second {
		t.Errorf("settling nothing took %v (%v with loading)", d, time.Since(began))
	}
}
