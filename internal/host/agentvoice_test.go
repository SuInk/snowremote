package host

import (
	"testing"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// typingMac is a computer whose focus is where the test says.
type typingMac struct {
	platform.Provider // nil: only what is below is used
	target            platform.TypingTarget
	ai                protocol.AIStatus
	locked            bool
	got               []protocol.InputEvent
}

func (m *typingMac) TypingTarget(uint32) platform.TypingTarget { return m.target }
func (m *typingMac) AIStatus(uint32) protocol.AIStatus         { return m.ai }
func (m *typingMac) LockStatus() platform.ScreenLockStatus {
	return platform.ScreenLockStatus{ScreenLocked: m.locked}
}
func (m *typingMac) InjectInput(ev protocol.InputEvent) error {
	m.got = append(m.got, ev)
	return nil
}

// Speech is typed only into a text box, and Enter pressed only when asked and nothing waits for a yes.
func TestWindowVoice(t *testing.T) {
	const enter = protocol.SubmitEnter
	for _, tc := range []struct {
		name          string
		mac           typingMac
		submit, force bool
		typed         bool
		key           protocol.SubmitAction
		unsure        bool
	}{
		{name: "text box", mac: typingMac{target: platform.TypingTextBox}, typed: true},
		{name: "AI's text box", mac: typingMac{target: platform.TypingTextBox}, submit: true, typed: true, key: enter},
		{name: "AI waits for approval", mac: typingMac{target: platform.TypingTextBox, ai: protocol.AIApproval}, submit: true, typed: true},
		{name: "nowhere", mac: typingMac{target: platform.TypingNowhere}, submit: true, force: true},
		{name: "password", mac: typingMac{target: platform.TypingPassword}, force: true},
		{name: "locked", mac: typingMac{target: platform.TypingTextBox, locked: true}, force: true},
		{name: "unknown", mac: typingMac{}, submit: true, unsure: true},
		{name: "unknown, forced", mac: typingMac{}, submit: true, force: true, typed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mac := tc.mac
			s := &Server{plat: &mac}
			res := s.windowVoice(protocol.AgentVoice{ID: "1", WindowID: 7, Text: "你好\n世界", Submit: tc.submit, Force: tc.force})
			if res.OK != tc.typed || res.Unsure != tc.unsure || (len(mac.got) == 1) != tc.typed {
				t.Fatalf("%+v, typed %v", res, mac.got)
			}
			if !tc.typed && !tc.unsure && res.Error == "" {
				t.Fatal("no reason given")
			}
			if tc.typed && (mac.got[0].Text != "你好 世界" || mac.got[0].Submit != tc.key || res.Submitted != (tc.key == enter)) {
				t.Fatalf("%+v, %+v", mac.got[0], res)
			}
		})
	}
}
