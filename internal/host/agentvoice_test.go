package host

import (
	"testing"

	"anyremote/internal/catalog"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// typingMac is a computer whose focus is where the test says.
type typingMac struct {
	platform.Provider // nil: only what is below is used
	target            platform.TypingTarget
	ai                protocol.AIStatus
	locked            bool
	windows           []protocol.WindowInfo
	got               []protocol.InputEvent
}

func (m *typingMac) TypingTarget(uint32) platform.TypingTarget   { return m.target }
func (m *typingMac) AIStatus(uint32) protocol.AIStatus           { return m.ai }
func (m *typingMac) ListWindows() ([]protocol.WindowInfo, error) { return m.windows, nil }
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

// AI coding app windows whose focus can't be inspected (VS Code family, GPUI, Metal, Codex, or
// Windows/Linux Chromium) accept speech without the unsure prompt, while generic apps still ask.
func TestWindowVoiceAcrossAIApps(t *testing.T) {
	reg := catalog.NewRegistry()
	wins := []protocol.WindowInfo{
		{WindowID: 101, AppName: "Codex", BundleID: "com.openai.codex", Title: "Codex"},
		{WindowID: 102, AppName: "Cursor", BundleID: "com.todesktop.230313mzl4w4u92", Title: "anyremote — Cursor"},
		{WindowID: 103, AppName: "Antigravity", BundleID: "com.google.antigravity", Title: "Antigravity"},
		{WindowID: 104, AppName: "Zed", BundleID: "dev.zed.Zed", Title: "Zed"},
		{WindowID: 105, AppName: "Goose", BundleID: "com.block.goose", Title: "Goose"},
		{WindowID: 199, AppName: "Finder", BundleID: "com.apple.finder", Title: "Downloads"},
	}

	// 1. Pure chat AI app (Codex / Goose) with TypingUnknown: types immediately and presses Enter.
	for _, wid := range []uint32{101, 105} {
		mac := typingMac{target: platform.TypingUnknown, windows: wins}
		s := &Server{plat: &mac, catalog: reg}
		res := s.windowVoice(protocol.AgentVoice{ID: "chat", WindowID: wid, Text: "重构登录逻辑", Submit: true})
		if !res.OK || res.Unsure || !res.Submitted || len(mac.got) != 1 || mac.got[0].Submit != protocol.SubmitEnter {
			t.Fatalf("chat window %d: res=%+v got=%+v", wid, res, mac.got)
		}
	}

	// 2. AI IDE (Cursor / Antigravity / Zed) with TypingUnknown: types immediately without unsure;
	// Enter is pressed only when Submit is requested and no approval prompt is active.
	for _, wid := range []uint32{102, 103, 104} {
		mac := typingMac{target: platform.TypingUnknown, windows: wins}
		s := &Server{plat: &mac, catalog: reg}
		res := s.windowVoice(protocol.AgentVoice{ID: "ide-type", WindowID: wid, Text: "加一个单元测试", Submit: false})
		if !res.OK || res.Unsure || res.Submitted || len(mac.got) != 1 || mac.got[0].Submit != protocol.SubmitNone {
			t.Fatalf("ide type window %d: res=%+v got=%+v", wid, res, mac.got)
		}

		macAuto := typingMac{target: platform.TypingUnknown, windows: wins}
		sAuto := &Server{plat: &macAuto, catalog: reg}
		resAuto := sAuto.windowVoice(protocol.AgentVoice{ID: "ide-submit", WindowID: wid, Text: "直接发送", Submit: true})
		if !resAuto.OK || resAuto.Unsure || !resAuto.Submitted || macAuto.got[0].Submit != protocol.SubmitEnter {
			t.Fatalf("ide auto-submit window %d: res=%+v got=%+v", wid, resAuto, macAuto.got)
		}

		macApproval := typingMac{target: platform.TypingUnknown, ai: protocol.AIApproval, windows: wins}
		sApproval := &Server{plat: &macApproval, catalog: reg}
		resApproval := sApproval.windowVoice(protocol.AgentVoice{ID: "ide-approval", WindowID: wid, Text: "等一下", Submit: true})
		if !resApproval.OK || resApproval.Submitted || macApproval.got[0].Submit != protocol.SubmitNone {
			t.Fatalf("ide approval guard window %d: res=%+v got=%+v", wid, resApproval, macApproval.got)
		}
	}

	// 3. Generic desktop app (Finder) with TypingUnknown still returns Unsure when not forced.
	macGeneric := typingMac{target: platform.TypingUnknown, windows: wins}
	sGeneric := &Server{plat: &macGeneric, catalog: reg}
	resGeneric := sGeneric.windowVoice(protocol.AgentVoice{ID: "finder", WindowID: 199, Text: "hello", Submit: true})
	if !resGeneric.Unsure || resGeneric.OK || len(macGeneric.got) != 0 {
		t.Fatalf("generic window should ask when unsure: res=%+v got=%+v", resGeneric, macGeneric.got)
	}
}

// Desktop labels can change with the app's language. Match the installed app
// by bundle ID and preserve dictation in the language the speaker used.
func TestWindowVoiceLanguages(t *testing.T) {
	reg := catalog.NewRegistry()
	for _, app := range []struct {
		name, bundle, mode string
	}{
		{"ChatGPT", "com.openai.codex", protocol.WindowVoiceSubmit},
		{"Claude", "com.anthropic.claudefordesktop", protocol.WindowVoiceSubmit},
		{"Antigravity", "com.google.antigravity", protocol.WindowVoiceType},
		{"Cursor", "com.todesktop.230313mzl4w4u92", protocol.WindowVoiceType},
		{"TextEdit", "com.apple.TextEdit", ""},
	} {
		t.Run(app.name, func(t *testing.T) {
			mac := &typingMac{target: platform.TypingTextBox, windows: []protocol.WindowInfo{
				{WindowID: 11, AppName: app.name, BundleID: app.bundle, Title: "新对话 · New chat"},
			}}
			s := &Server{plat: mac, catalog: reg}
			if got := s.windowVoiceMode(11); got != app.mode {
				t.Fatalf("got mode %q, want %q", got, app.mode)
			}
			submit := app.mode == protocol.WindowVoiceSubmit
			for _, text := range []string{"请总结这个窗口。", "Describe this window.", "把 Preview 翻译成日文：プレビュー 🍎"} {
				mac.got = nil
				res := s.windowVoice(protocol.AgentVoice{WindowID: 11, Text: text, Submit: submit})
				if !res.OK || res.Submitted != submit || len(mac.got) != 1 || mac.got[0].Text != text || mac.got[0].WindowID != 11 {
					t.Fatalf("result %+v, events %+v", res, mac.got)
				}
			}
		})
	}
}
