package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

// The Mac takes a position that isn't there for the middle of the screen: 0, the edge, must be sent.
func TestInputEventSendsTheEdge(t *testing.T) {
	b, _ := json.Marshal(InputEvent{Kind: InputMouseMove, RX: 0, RY: 0})
	if s := string(b); !strings.Contains(s, `"rx":0`) || !strings.Contains(s, `"ry":0`) {
		t.Fatal(s)
	}
}
