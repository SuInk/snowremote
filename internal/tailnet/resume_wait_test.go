package tailnet

import (
	"context"
	"testing"
	"time"
)

// Coming back from the background that hangs doesn't hold a dial forever.
func TestWaitResumedEnds(t *testing.T) {
	resuming.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	began := time.Now()
	waitResumed(ctx)
	if d := time.Since(began); d < 90*time.Millisecond || d > 2*time.Second {
		t.Fatalf("waited %v", d)
	}
	resuming.Unlock()
	waitResumed(context.Background())
	if !resuming.TryLock() {
		t.Fatal("left locked")
	}
	resuming.Unlock()
}
