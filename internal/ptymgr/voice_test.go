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

// Codex says only in its title that it waits for an answer once it has waited a while: speech must not
// answer it then either.
func TestSendPromptLeavesCodexsQuestionAlone(t *testing.T) {
	m := NewManager(nil)
	defer m.CloseAll()
	codex, err := m.Create(protocol.TermCreateRequest{PresetID: "codex", Args: []string{"-c",
		`printf 'Allow Computer Use?'; i=0; while [ $i -lt 400 ]; do printf '\033[?2026h\033[39m\033[49m\033[0m\033[?2026l'; i=$((i+1)); done; ` +
			`printf '\033]0;[ ! ] Action Required | project\007'; read y; echo "ANSWERED"`}}, "/bin/sh")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the question", 3*time.Second, func() bool { return codex.Info().AIStatus == protocol.AIApproval })
	if err := codex.SendPrompt("继续"); err == nil {
		t.Fatal("speech was typed into the question")
	}
	time.Sleep(300 * time.Millisecond)
	if strings.Contains(screenOf(codex), "ANSWERED") {
		t.Fatal("the question was answered")
	}
}

// A plain shell automatically enables VoiceText while an AI CLI agent runs in its foreground,
// wraps prompts in bracketed paste only when DECSET 2004 is active, and disables Voice as soon as
// the agent exits back to the shell prompt.
func TestShellDetectsForegroundAgentAndBracketedPaste(t *testing.T) {
	dir := t.TempDir()
	fakeGemini := dir + "/gemini"
	script := "#!/bin/sh\nprintf '\\033[?2004hREADY\\n'\nIFS= read -r line\nprintf 'HEX:%s\\n' \"$(printf '%s' \"$line\" | od -An -tx1 | tr -d ' \\n')\"\nprintf '\\033[?2004l'\n"
	if err := os.WriteFile(fakeGemini, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	m := NewManager(nil)
	defer m.CloseAll()
	sh, err := m.Create(protocol.TermCreateRequest{PresetID: "shell", Command: "/bin/sh"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if sh.Info().Voice != "" {
		t.Fatalf("idle shell had Voice=%q", sh.Info().Voice)
	}

	// Launch gemini inside the plain shell.
	if err := sh.WriteInput([]byte(fakeGemini + "\n")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "gemini ready in shell", 4*time.Second, func() bool {
		return strings.Contains(screenOf(sh), "READY") && sh.Info().Voice == protocol.VoiceText
	})

	// Because fakeGemini emitted \x1b[?2004h, SendPrompt wraps in \x1b[200~...\x1b[201~ (1b5b3230307e ... 1b5b3230317e).
	if err := sh.SendPrompt("hi"); err != nil {
		t.Fatalf("SendPrompt to foreground agent in shell: %v", err)
	}
	waitFor(t, "bracketed paste received", 3*time.Second, func() bool {
		return strings.Contains(screenOf(sh), "HEX:1b5b3230307e68691b5b3230317e")
	})

	// Once fakeGemini finishes and returns to /bin/sh, Voice immediately turns back off.
	waitFor(t, "shell voice disabled after agent exit", 3*time.Second, func() bool {
		return sh.Info().Voice == ""
	})
	if err := sh.SendPrompt("echo oops"); err == nil {
		t.Fatal("shell accepted speech after agent exited")
	}
}

func TestClassifyArgvCoversAllCatalogAgents(t *testing.T) {
	for _, argv := range [][]string{
		{"claude"},
		{"/opt/homebrew/bin/node", "/opt/homebrew/bin/claude", "--continue"},
		{"node", "/Users/dev/.npm/_npx/123/node_modules/@google/gemini-cli/bundle/gemini.js"},
		{"python3.12", "/Users/dev/.local/bin/aider", "--model", "sonnet"},
		{"/Applications/Antigravity.app/Contents/Resources/app/bin/agy"},
		{"cursor-agent"},
		{"kiro-cli"},
		{"codebuddy"},
		{"opencode"},
		{"goose"},
		{"amp"},
		{"qwen"},
		{"kimi"},
		{"droid"},
		{"crush"},
		{"iflow"},
		{"copilot"},
	} {
		if a, _ := classifyArgv(argv); !a {
			t.Errorf("classifyArgv(%v) = false, want agent=true", argv)
		}
	}
	if a, r := classifyArgv([]string{"ssh", "dev@box"}); a || !r {
		t.Errorf("classifyArgv(ssh) = (%v, %v), want (false, true)", a, r)
	}
	if a, r := classifyArgv([]string{"/bin/zsh", "-l"}); a || r {
		t.Errorf("classifyArgv(zsh) = (%v, %v), want (false, false)", a, r)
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
