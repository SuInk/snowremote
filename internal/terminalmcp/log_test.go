package terminalmcp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAccessLog(t *testing.T) {
	b := newBridge(config{})
	b.logDir = t.TempDir()
	b.targetsList(t.Context(), nil, struct{}{})
	b.open(t.Context(), nil, openArgs{Target: "secret-target"})
	b.write(t.Context(), nil, writeArgs{Handle: "secret-handle", Text: "secret-text"})
	events, err := AccessLog(b.logDir)
	if err != nil || len(events) != 3 || events[0].OK || events[0].Action != "terminal_write" || events[1].OK || !events[2].OK {
		t.Fatal(events, err)
	}
	data, _ := json.Marshal(events)
	if strings.Contains(string(data), "secret") {
		t.Fatal("sensitive argument logged")
	}
	now := time.Now()
	for i := 0; i < logLimit+2; i++ {
		if err := appendEvent(b.logDir, AccessEvent{Time: now.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	names, err := eventFiles(b.logDir)
	if err != nil || len(names) != logLimit {
		t.Fatal(len(names), err)
	}
	events, err = AccessLog(b.logDir)
	if err != nil || len(events) != logLimit || !events[logLimit-1].Time.Equal(now.Add(2*time.Second)) {
		t.Fatal(err)
	}
}
