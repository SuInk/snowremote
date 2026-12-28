package platform

import (
	"testing"
	"time"
)

func TestWindowsSessionCache(t *testing.T) {
	var cache winSessionCache
	now := time.Now()
	noLogin := func() loginDisplay { return loginDisplay{} }
	for i, step := range []struct {
		read, want winAttachment
		generation uint64
	}{
		{winUnknown, winUnknown, 0}, // WTS service unavailable on a local PC
		{winLocal, winLocal, 1},
		{winRDP, winRDP, 2},
		{winDisconnected, winDisconnected, 3},
		{winUnknown, winDisconnected, 3}, // reconnect still in progress
		{winDisconnected, winDisconnected, 3},
		{winRDP, winRDP, 4},     // same attachment, different capture generation
		{winLocal, winLocal, 5}, // direct tscon handoff
	} {
		got := cache.current(now, func() winAttachment { return step.read }, noLogin)
		if got.attachment != step.want || got.generation != step.generation {
			t.Fatalf("step %d: %+v", i, got)
		}
		if cache.current(now.Add(sessionPoll-1), func() winAttachment {
			t.Fatal("queried WTS again for the next frame")
			return winUnknown
		}, noLogin) != got {
			t.Fatal("cached state changed")
		}
		now = now.Add(sessionPoll)
	}
}
