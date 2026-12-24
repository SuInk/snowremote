package host

import (
	"errors"
	"strings"
	"testing"

	"anyremote/internal/protocol"
)

type skyMac struct {
	typingMac
	installed    bool
	action, text string
	fail         error
}

func (m *skyMac) HasSkydive() bool { return m.installed }
func (m *skyMac) Skydive(action, text string) error {
	m.action, m.text = action, text
	return m.fail
}

func TestSkydiveActions(t *testing.T) {
	for _, action := range []string{"open", "send", "stop"} {
		mac := &skyMac{installed: true}
		s := &Server{plat: mac}
		req := protocol.AgentVoice{ID: "123", Skydive: action}
		if action == "send" {
			req.Text = "  看一下\n第  2 行 🍎  "
		}
		res := s.skydive(req)
		if !res.OK || res.ID != req.ID || res.Submitted != (action == "send") || mac.action != action ||
			mac.text != strings.TrimSpace(req.Text) || len(mac.got) != 0 {
			t.Fatalf("%s: result %+v, action %s text %q", action, res, mac.action, mac.text)
		}
	}
}

func TestSkydiveRejectsUnsafeInput(t *testing.T) {
	mac := &skyMac{installed: true}
	s := &Server{plat: mac}
	for _, req := range []protocol.AgentVoice{
		{Skydive: "oops"}, {Skydive: "open", Text: "text"}, {Skydive: "stop", Text: "text"},
		{Skydive: "send", Text: "   "}, {Skydive: "send", Text: "a\x00b"},
		{Skydive: "send", Text: strings.Repeat("🍎", 2049)},
		{Skydive: "send", Text: "text", WindowID: 42}, {Skydive: "send", Text: "text", SessionID: "tty"},
		{Skydive: "send", Text: "text", Audio: []byte{1}}, {Skydive: "send", Text: "text", Force: true},
	} {
		if res := s.skydive(req); res.OK || res.Error == "" {
			t.Errorf("accepted invalid %s", req.Skydive)
		}
	}
	req := protocol.AgentVoice{Skydive: "send", Text: "text"}
	mac.locked = true
	if s.skydive(req).OK {
		t.Error("locked")
	}
	mac.locked = false
	mac.installed = false
	if s.skydive(req).OK {
		t.Error("missing app")
	}
	mac.installed = true
	s.skydiveMu.Lock()
	if s.skydive(req).OK {
		t.Error("busy")
	}
	s.skydiveMu.Unlock()
	if mac.action != "" || len(mac.got) != 0 {
		t.Fatal("unexpected input")
	}
	mac.fail = errors.New("draft exists")
	if res := s.skydive(req); res.OK || res.Submitted || res.Error != mac.fail.Error() || len(mac.got) != 0 {
		t.Fatalf("unexpected fallback: %+v", res)
	}
	if (&Server{plat: &typingMac{}}).skydive(req).OK {
		t.Error("unsupported host")
	}
}
