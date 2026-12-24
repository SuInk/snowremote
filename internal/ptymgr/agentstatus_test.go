package ptymgr

import (
	"strings"
	"testing"

	"anyremote/internal/protocol"
)

func TestClassifyAgentScreen(t *testing.T) {
	// As Codex 0.180 draws it: word by word, then redraws of nothing and a blinking title for as long
	// as it waits.
	codexAsks := "\x1b]0;⠦ project\x07\x1b[12;3HAllow\x1b[12;9HComputer\x1b[12;18HUse\x1b[12;22Hto\x1b[12;25Huse\x1b[12;29H\"Calculator\"?" +
		"\x1b[15;3H› 1. Allow\x1b[15;30HRun the tool and continue\x1b[20;3Henter\x1b[20;9Hto\x1b[20;12Hsubmit | esc\x1b[20;25Hto\x1b[20;28Hcancel"
	waits := strings.Repeat("\x1b]0;[ . ] Action Required | project\x07"+strings.Repeat("\x1b[?2026h\x1b[39m\x1b[49m\x1b[0m\x1b[?2026l", 16)+
		"\x1b]0;[ ! ] Action Required | project\x07"+strings.Repeat("\x1b[?2026h\x1b[39m\x1b[49m\x1b[0m\x1b[?2026l", 16), 10)
	cases := []struct {
		name  string
		raw   string
		want  protocol.AIStatus
		known bool
	}{
		{"claude working", "\x1b]0;✳ Fix tests\x07\x1b[2K\r✻ Thinking… (12s · ↓ 1.2k tokens · esc to interrupt)\r\n╭────╮\r\n│ >  │\r\n╰────╯", protocol.AIWorking, true},
		{"claude asks", "Bash command\r\n  rm -rf build\r\nDo you want to proceed?\r\n❯ 1. Yes\r\n  2. No, and tell Claude what to do differently (esc)", protocol.AIApproval, true},
		{"codex working", "\x1b[1m•\x1b[0m Working (5s • esc to interrupt)\r\n▌ Ask Codex to do anything", protocol.AIWorking, true},
		{"codex asks", codexAsks + waits[:200], protocol.AIApproval, true},
		{"codex has been asking for a while", waits[len(waits)-8*1024:], protocol.AIApproval, true},
		{"codex was answered", codexAsks + waits + "\x1b]0;⠦ project\x07• Working (5s • esc to interrupt)", protocol.AIWorking, true},
		{"codex done after a question", waits[len(waits)-4*1024:] + "\x1b]0;project\x07• Done.\r\n› Ask Codex to do anything\r\n  ? for shortcuts", protocol.AIIdle, false},
		{"gemini working", "⠼ Reading files (esc to cancel, 3s)\r\n> Type your message", protocol.AIWorking, true},
		{"claude idle", "\x1b]0;Claude Code\x07⏺ Done. All tests pass.\r\n╭──────────╮\r\n│ > Try \"fix lint\" │\r\n╰──────────╯\r\n  ? for shortcuts", protocol.AIIdle, false},
		{"old spinner scrolled away", "⠋ Working\r\n" + "line\r\nline\r\nline\r\nline\r\nline\r\nline\r\nline\r\nline\r\nline\r\n$ ", protocol.AIIdle, false},
		{"shell", "plan@mac ~ % ls\r\nfoo bar\r\nplan@mac ~ % ", protocol.AIIdle, false},
	}
	for _, c := range cases {
		v := newVTScreen(120, 36)
		v.Write([]byte(c.raw))
		got := v.view().read()
		if got.status != c.want || got.known != c.known {
			t.Errorf("%s: got %q known=%v, want %q known=%v", c.name, got.status, got.known, c.want, c.known)
		}
	}
}

func TestRingTail(t *testing.T) {
	r := newRingBuffer(8)
	r.Write([]byte("abcdef"))
	if got := string(r.Tail(3)); got != "def" {
		t.Fatalf("tail %q", got)
	}
	r.Write([]byte("ghij")) // wraps
	if got := string(r.Tail(5)); got != "fghij" {
		t.Fatalf("tail after wrap %q", got)
	}
	if got := string(r.Tail(100)); got != "cdefghij" {
		t.Fatalf("tail all %q", got)
	}
}
