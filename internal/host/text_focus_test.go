package host

import (
	"encoding/json"
	"testing"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// slowMac answers each look for a text box in turn, the last answer from then on.
type slowMac struct {
	platform.Provider // nil: only what is below is used
	answers           [][2]bool
	asked             int
	onAsk             func(n int)
}

func (m *slowMac) TextInputAt(uint32, float64, float64) (editable, known bool) {
	a := m.answers[min(m.asked, len(m.answers)-1)]
	m.asked++
	if m.onAsk != nil {
		m.onAsk(m.asked)
	}
	return a[0], a[1]
}

// An app that is slow to say its text box has the focus still brings up the keyboard; a click that is
// no longer the last one doesn't.
func TestTextFocusWaits(t *testing.T) {
	first, every, short, long := textFocusFirst, textFocusEvery, textFocusFor, textFocusUnknown
	textFocusFirst, textFocusEvery, textFocusFor, textFocusUnknown = 0, time.Millisecond, 40*time.Millisecond, 400*time.Millisecond
	defer func() { textFocusFirst, textFocusEvery, textFocusFor, textFocusUnknown = first, every, short, long }()

	yes, no, unknown := [2]bool{true, true}, [2]bool{false, true}, [2]bool{false, false}
	for _, tc := range []struct {
		name    string
		answers [][2]bool
		newer   bool // another click while it looks
		want    string
	}{
		{"at once", [][2]bool{yes}, false, "yes"},
		{"focus moves late", [][2]bool{no, no, yes}, false, "yes"},
		{"tree still being built", [][2]bool{unknown, unknown, unknown, yes}, false, "yes"},
		{"not a text box", [][2]bool{no}, false, "no"},
		{"never known", [][2]bool{unknown}, false, ""},
		{"clicked again", [][2]bool{no, no, yes}, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &clientConn{ctrlOut: make(chan []byte, 4)}
			mac := &slowMac{answers: tc.answers}
			if tc.newer {
				mac.onAsk = func(n int) {
					if n == 2 {
						c.clicks.Add(1)
					}
				}
			}
			c.srv = &Server{plat: mac}
			if got := focusTold(t, c, func() { c.reportTextFocus(7, 0.5, 0.5) }); got != tc.want {
				t.Fatalf("told %q, want %q", got, tc.want)
			}
		})
	}
}

// focusTold is what the phone hears of a click while f runs: "yes", "no", or nothing.
func focusTold(t *testing.T, c *clientConn, f func()) string {
	t.Helper()
	f()
	select {
	case raw := <-c.ctrlOut:
		var env protocol.Envelope
		var p protocol.TextFocus
		if json.Unmarshal(raw, &env) != nil || env.Type != protocol.MsgTextFocus || json.Unmarshal(env.Payload, &p) != nil {
			t.Fatalf("sent %s", raw)
		}
		if p.Editable {
			return "yes"
		}
		return "no"
	default:
		return ""
	}
}
