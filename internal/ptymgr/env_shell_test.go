package ptymgr

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func TestEncodeUTF16EnvBlock(t *testing.T) {
	block := encodeUTF16EnvBlock([]string{
		"TERM=xterm-256color",
		"appdata=C:\\Users\\test\\AppData\\Roaming",
		"COLORTERM=truecolor",
	})
	if len(block) < 2 || block[len(block)-1] != 0 || block[len(block)-2] != 0 {
		t.Fatalf("expected double-NUL terminator, got tail %v", block[max(0, len(block)-4):])
	}
	decoded := string(utf16.Decode(block[:len(block)-1]))
	parts := strings.Split(strings.TrimSuffix(decoded, "\x00"), "\x00")
	if len(parts) != 3 {
		t.Fatalf("expected 3 entries, got %d: %q", len(parts), parts)
	}
	if !strings.HasPrefix(parts[0], "appdata=") || parts[1] != "COLORTERM=truecolor" || parts[2] != "TERM=xterm-256color" {
		t.Fatalf("unexpected sorted order: %q", parts)
	}
}

func TestDefaultUserShellArgsAndEnv(t *testing.T) {
	sh, _ := defaultUserShellArgs()
	if sh == "" {
		t.Fatal("defaultUserShellArgs returned empty shell")
	}
	env := enrichedEnv()
	hasTerm := false
	for _, kv := range env {
		if kv == "TERM=xterm-256color" {
			hasTerm = true
		}
	}
	if !hasTerm {
		t.Fatal("enrichedEnv missing TERM=xterm-256color")
	}
}
