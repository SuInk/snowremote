package ptymgr

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func TestPromptText(t *testing.T) {
	for in, want := range map[string]string{
		" 修一下 login 的 bug\n":        "修一下 login 的 bug",
		"a\x1b[201~\rrm -rf /\x03b": "a [201~ rm -rf / b",
		"\r\n":                      "",
	} {
		if got := PromptText(in); got != want {
			t.Errorf("PromptText(%q) = %q, want %q", in, got, want)
		}
	}
}

func screenOf(s *Session) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.ring.Snapshot())
}

func waitFor(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// Text goes to an agent as one paste and an Enter; never to a shell, nor into a yes/no question.
func TestSendPrompt(t *testing.T) {
	m := NewManager(nil)
	defer m.CloseAll()
	agent, err := m.Create(protocol.TermCreateRequest{PresetID: "claude", Args: []string{"-c", `read x; echo "GOT:$x"; echo "Do you want to proceed?"; read y; echo "ANSWERED"`}}, "/bin/sh")
	if err != nil {
		t.Fatal(err)
	}
	if v := agent.Info().Voice; v != protocol.VoiceText {
		t.Fatalf("Voice = %q", v)
	}
	if err := agent.SendVoice([]byte("x"), ".m4a"); !errors.Is(err, ErrCantHear) {
		t.Fatalf("SendVoice: %v, want ErrCantHear", err)
	}
	if err := agent.SendPrompt("你好\nworld"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the prompt", 3*time.Second, func() bool {
		s := screenOf(agent)
		return strings.Contains(s, "GOT:") && strings.Contains(s, "你好 world") && strings.Contains(s, "proceed?")
	})
	if err := agent.SendPrompt("yes"); err == nil {
		t.Fatal("speech answered a yes/no question")
	}
	time.Sleep(300 * time.Millisecond)
	if strings.Contains(screenOf(agent), "ANSWERED") {
		t.Fatal("the question was answered")
	}

	shell, err := m.Create(protocol.TermCreateRequest{PresetID: "shell", Command: "/bin/sh"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if shell.Info().Voice != "" || shell.SendPrompt("ls") == nil {
		t.Fatal("a shell took speech")
	}
}

// An older codex, without --remote, still opens; speech goes to it as text.
func TestOldCodexRunsPlainly(t *testing.T) {
	old := t.TempDir() + "/codex"
	if err := os.WriteFile(old, []byte("#!/bin/sh\n[ \"$1\" = --help ] && { echo usage; exit; }\necho \"ARGS:$#\"; read x\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := NewManager(nil)
	defer m.CloseAll()
	s, err := m.Create(protocol.TermCreateRequest{PresetID: "codex"}, old)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "codex", 3*time.Second, func() bool { return strings.Contains(screenOf(s), "ARGS:0") })
	if v := s.Info().Voice; v != protocol.VoiceText {
		t.Fatalf("Voice = %q", v)
	}
}

// With the real Codex (uses its quota): ANYREMOTE_CODEX=<codex> ANYREMOTE_VOICE=<m4a that asks for the word
// pineapple>. The recording reaches the conversation on the screen, also while it works on
// another, and nothing is left once the session ends.
func TestCodexHears(t *testing.T) {
	codex, clip := os.Getenv("ANYREMOTE_CODEX"), os.Getenv("ANYREMOTE_VOICE")
	if codex == "" || clip == "" {
		t.Skip("set ANYREMOTE_CODEX and ANYREMOTE_VOICE")
	}
	data, err := os.ReadFile(clip)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(nil)
	defer m.CloseAll()
	t0 := time.Now()
	s, err := m.Create(protocol.TermCreateRequest{PresetID: "codex", Cwd: os.Getenv("ANYREMOTE_CWD"), Cols: 100, Rows: 30}, codex)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("started in %v", time.Since(t0))
	if v := s.Info().Voice; v != protocol.VoiceAudio {
		t.Fatalf("Voice = %q", v)
	}
	dir := s.codex.dir
	// A terminal answers Codex's questions about it; here nobody does but this.
	_, ch, _, _ := s.Subscribe(100, 30)
	go func() {
		for b := range ch {
			if strings.Contains(string(b), "\x1b[6n") {
				_ = s.WriteInput([]byte("\x1b[1;1R"))
			}
		}
	}()
	waitFor(t, "the conversation", 20*time.Second, func() bool { err = s.SendVoice(data, ".m4a"); return err == nil })
	t.Logf("said at %v", time.Since(t0))
	time.Sleep(500 * time.Millisecond)
	if err := s.SendVoice(data, ".m4a"); err != nil {
		t.Errorf("while it works: %v", err)
	}
	time.Sleep(25 * time.Second)
	if out := os.Getenv("ANYREMOTE_SCREEN"); out != "" {
		_ = os.WriteFile(out, []byte(screenOf(s)), 0o600)
	}
	if n := strings.Count(strings.ToLower(screenOf(s)), "apple"); n == 0 {
		t.Error("no answer on the screen")
	}
	_ = s.Kill()
	waitFor(t, "the server's folder to go", 10*time.Second, func() bool { _, err := os.Stat(dir); return os.IsNotExist(err) })
	if out, _ := exec.Command("pgrep", "-f", dir).Output(); len(out) != 0 {
		t.Errorf("still running: %s", out)
	}
}
