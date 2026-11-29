package ptymgr

import (
	"testing"

	"anyremote/internal/protocol"
)

func TestClassifyAgentScreen(t *testing.T) {
	cases := []struct {
		name  string
		raw   string
		want  protocol.AIStatus
		known bool
	}{
		{"claude working", "\x1b]0;✳ Fix tests\x07\x1b[2K\r✻ Thinking… (12s · ↓ 1.2k tokens · esc to interrupt)\r\n╭────╮\r\n│ >  │\r\n╰────╯", protocol.AIWorking, true},
		{"claude asks", "Bash command\r\n  rm -rf build\r\nDo you want to proceed?\r\n❯ 1. Yes\r\n  2. No, and tell Claude what to do differently (esc)", protocol.AIApproval, true},
		{"codex working", "\x1b[1m•\x1b[0m Working (5s • esc to interrupt)\r\n▌ Ask Codex to do anything", protocol.AIWorking, true},
		{"gemini working", "⠼ Reading files (esc to cancel, 3s)\r\n> Type your message", protocol.AIWorking, true},
		{"claude idle", "\x1b]0;Claude Code\x07⏺ Done. All tests pass.\r\n╭──────────╮\r\n│ > Try \"fix lint\" │\r\n╰──────────╯\r\n  ? for shortcuts", protocol.AIIdle, false},
		{"old spinner scrolled away", "⠋ Working\r\n" + "line\r\nline\r\nline\r\nline\r\nline\r\nline\r\nline\r\nline\r\nline\r\n$ ", protocol.AIIdle, false},
		{"shell", "plan@mac ~ % ls\r\nfoo bar\r\nplan@mac ~ % ", protocol.AIIdle, false},
	}
	for _, c := range cases {
		got, known := ClassifyAgentScreen([]byte(c.raw))
		if got != c.want || known != c.known {
			t.Errorf("%s: got %q known=%v, want %q known=%v", c.name, got, known, c.want, c.known)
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
