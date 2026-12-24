package ptymgr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

const (
	working  = protocol.AIWorking
	approval = protocol.AIApproval
	idle     = protocol.AIIdle
)

// What Claude Code 2.1.357 and Codex 0.180 really wrote to a 110x34 terminal, up to that moment.
func TestRecordedAgents(t *testing.T) {
	cases := []struct {
		file     string
		screen   protocol.AIStatus
		reported string
	}{
		{"claude-trust", approval, ""}, // "Trust this folder?" at startup
		{"claude-idle", idle, ""},
		{"claude-working", working, ""},
		{"claude-asks", approval, ""},
		{"claude-done", idle, ""},
		{"codex-idle", idle, "idle"},
		{"codex-asks", approval, "blocked"},
		{"codex-done", idle, "done"},
	}
	for _, c := range cases {
		raw, err := os.ReadFile("testdata/" + c.file + ".term")
		if err != nil {
			t.Fatal(err)
		}
		// Reads cut the output anywhere: in a sequence, in a character.
		for _, step := range []int{len(raw), 1, 7} {
			v := newVTScreen(110, 34)
			for i := 0; i < len(raw); i += step {
				v.Write(raw[i:min(i+step, len(raw))])
			}
			if got := v.view().read(); got.status != c.screen {
				t.Errorf("%s (by %d): the screen reads as %q, want %q", c.file, step, got.status, c.screen)
			}
			if got, _ := v.programs.current(0); got != c.reported {
				t.Errorf("%s: reported %q, want %q", c.file, got, c.reported)
			}
			if strings.HasPrefix(c.file, "claude") != v.probed {
				t.Errorf("%s: probed = %v", c.file, v.probed)
			}
		}
	}
}

// The screens of agents that weren't at hand, put together from what the session managers ccmanager,
// agent-deck and claude-squad look for in them. Narrow ones are as a phone shows them.
// Screens of the real programs, 110x34, one per moment. The part of the name after the dash is the
// moment; "prose" is a finished answer that ends in a question and has a numbered list in it.
func TestRealScreens(t *testing.T) {
	want := map[string]protocol.AIStatus{
		"trust": protocol.AIApproval, "idle": protocol.AIIdle, "working": protocol.AIWorking,
		"asks": protocol.AIApproval, "done": protocol.AIIdle, "prose": protocol.AIIdle,
	}
	files, err := filepath.Glob("testdata/screens/*.txt")
	if err != nil || len(files) < 55 {
		t.Fatalf("%d screens, %v", len(files), err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(filepath.Base(f), ".txt")
		_, moment, _ := strings.Cut(name, "-")
		status, ok := want[moment]
		if !ok {
			t.Errorf("%s: unknown moment", name)
			continue
		}
		head, body, _ := strings.Cut(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		title := strings.TrimPrefix(head, "title: ")
		lines := strings.Split(body, "\n")
		if got := (screenView{lines: lines, title: title}).read().status; got != status {
			t.Errorf("%s: %q, want %q", name, got, status)
		}
	}
}

func TestAgentScreens(t *testing.T) {
	box := "\n╭──────────────────────────╮\n│ >                        │\n╰──────────────────────────╯\n"
	cases := []struct {
		name, title, screen string
		want                protocol.AIStatus
	}{
		{"gemini asks", "", "│ Allow execution of: 'npm test'?\n│ ● 1. Yes, allow once\n│   2. Yes, allow always\n│   3. No, suggest changes (esc)", approval},
		{"gemini asks, in its title", "✋  Action Required (web)", "whatever", approval},
		{"gemini works, in its title", "✦  Working… (web)", "whatever", working},
		{"gemini works", "", "⠏ Reading the tests (esc to cancel, 14s)" + box, working},
		{"gemini idle", "◇  Ready (web)", "✦ I updated the file." + box + "~/web   no sandbox   gemini-3-pro", idle},
		{"copilot asks", "", "│ Do you want to run this command?\n│\n│ ❯ 1. Yes\n│   2. No, and tell Copilot what to do differently (Esc)\n│\n│ Confirm with number keys or ↑↓ keys and Enter", approval},
		{"copilot works", "", "● Working on it (Esc to cancel · 1.2 KiB)" + box, working},
		{"cursor asks", "", "Run this command?\nNot in allowlist: npm test\n → Run (once) (y) (enter)\n   Add Shell(npm) to allowlist? (tab)\n   Skip (esc or n)", approval},
		{"cursor works", "", " ⬡ Generating….  1.2k tokens\n\n → Add a follow-up                 ctrl+c to stop", working},
		{"cursor idle", "", "  Done, the tests pass.\n\n → Add a follow-up\n\n  Auto · 12%\n  / commands · @ files", idle},
		{"opencode asks", "", "┃ △ Permission required\n┃ # Shell command\n┃ $ npm test\n┃\n┃ Allow once   Allow always   Reject     ⇆ select  enter confirm", approval},
		{"opencode works", "", "┃ > \n┃ Build  Claude\n  ■■⬝⬝⬝⬝  esc interrupt        tab agents  ctrl+p commands", working},
		{"opencode idle", "", "▣ Build · done · 12s\n┃ \n┃ Build  Claude\n                 tab agents  ctrl+p commands", idle},
		{"aider asks", "", "npm install left-pad\nRun shell command? (Y)es/(N)o/(D)on't ask again [Yes]:", approval},
		{"aider idle", "", "Tokens: 2.1k sent, 300 received.\n────────────────────\nmain.py\n>", idle},
		{"droid works", "", "⠹ Thinking...  (Press ESC to stop)\n" + box, working},
		{"droid asks", "", " EXECUTE  (npm test, impact: low)\n\n> Yes, allow\n  Yes, and always allow low impact commands\n  No, cancel\n\n  Use ↑↓ to navigate, Enter to select, Esc to cancel", approval},
		{"amp works", "", "≈ Running tools…   Esc to cancel" + box, working},
		{"amp asks", "", "Run this command?\nnpm test\n▸ Approve\n  Allow All for This Session\n  Deny with Feedback", approval},
		{"qwen works", "", "⠼ 正在读取文件 (esc 取消, 3s)" + box, working},
		{"kimi asks", "", "╭─ approval ─────╮\n│ Shell is requesting approval to run command:\n│ npm test\n│ → [1] Approve once\n│   [2] Approve for this session\n│   [3] Reject", approval},
		{"kimi asks, plainly", "", "npm test\nProceed? [y/n]", approval},
		{"crush asks", "", "  Permission Required\n  Tool  Bash\n  Command npm test\n   Allow    Allow for Session    Deny", approval},
		{"goose asks", "", "◆  Goose would like to call the above tool, do you allow?\n│  ● Allow (Allow the tool call once)\n│  ○ Always Allow\n│  ○ Deny", approval},
		{"kiro asks", "", "Allow this action? Use 't' to trust (always allow) this tool for the session. [y/n/t]:\n\n>", approval},
		{"kiro works", "", "⠧ Thinking...", working},
		{"antigravity works", "", "⣾ Working...\n────────────────\n>\n────────────────\nesc to cancel        Gemini 3 Pro", working},
		{"antigravity idle", "", "  Done.\n────────────────\n>\n────────────────\n? for shortcuts        Gemini 3 Pro", idle},
		{"grok asks", "", "│ Run npm test?\n│ 1 (●) Yes, proceed\n│ 2 (○) No, reject (type to add feedback)\n│ 1/2:select  Enter:confirm", approval},
		{"grok works", "", "⠙ Waiting for response… 4s\n╭───────╮\n│ ❯ \n╰───────╯", working},
		{"devin works", "", "  esc twice to interrupt\n────\n❯ \n────", working},
		{"iflow asks", "", "是否允许执行: npm test？\n● 1. 是，允许一次\n  2. 是，始终允许\n  3. 否，建议修改 (esc)", approval},
		{"unknown agent asks", "", "Write 3 files?\n  ▸ Accept\n    Reject", approval},
		{"unknown agent works", "", "✶ Pondering… (1m 3s · ↑ 2k tokens)\n────\n❯ \n────", working},
		{"claude asks, on a phone", "✳ Fix it", " Do you want to\n proceed?\n ❯ 1. Yes\n   2. Yes, and\n      don't ask\n      again\n   3. No\n esc to cancel", approval},
		{"claude asks with its own question", "✳ Fix it", " Which database?\n ❯ 1. Postgres\n      The usual\n   2. SQLite\n   3. Type something.\n Enter to select · ↑/↓ to navigate · Esc to cancel", approval},

		// What an agent wrote is no question of its program's: its input box is there.
		{"prose with a question", "✳ Fix it", "⏺ Two ways:\n  1. Yes, rewrite it\n  2. No, keep it\n  Do you want to proceed with the first one?\n\n────\n❯ \n────\n  ? for shortcuts", idle},
		{"prose about keys", "", "• Press Enter to confirm or Esc to cancel closes the dialog.\n\n› Ask Codex to do anything\n\n  ? for shortcuts", idle},
		{"finished steps", "✳ Fix it", "⏺ Bash(npm test)\n  ⎿  12 passed\n⏺ All done.\n✻ Churned for 8s · done 1:31 AM\n────\n❯ \n────", idle},
		{"a typed command", "", "• Done.\n› 1. Fix the login page and\n  2. run the tests\n  gpt-6.3 · ~/web", idle},
		{"a list in the answer", "", "Next steps\n● 1. Run the tests\n● 2. Ship it\n\n> \n", idle},
	}
	for _, c := range cases {
		v := newVTScreen(100, 30)
		if c.title != "" {
			v.Write([]byte("\x1b]0;" + c.title + "\x07"))
		}
		v.Write([]byte(strings.ReplaceAll(c.screen, "\n", "\r\n")))
		if got := v.view().read(); got.status != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got.status, c.want)
		}
	}
}

func TestVTScreen(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"rewrites one word", "I like it\x1b[1;3Hwant\x1b[K to", "I want to"},
		{"wraps only with the next character", "0123456789\r\nab", "0123456789\nab"},
		{"wraps", "0123456789ab", "0123456789\nab"},
		{"wide characters", "你好吗\x1b[1;3HX", "你X 吗"},
		{"a wide character doesn't fit at the edge", "012345678你", "012345678\n你"},
		{"scrolls", "a\r\nb\r\nc\r\nd\r\ne", "b\nc\nd\ne"},
		{"scrolls a region", "a\r\nb\r\nc\r\nd\x1b[2;3r\x1b[3;1H\nX", "a\nc\nX\nd"},
		{"inserts and deletes lines", "a\r\nb\r\nc\x1b[1;1H\x1b[L\x1b[3;1H\x1b[M", "\na\nc"},
		{"inserts and deletes characters", "abcdef\x1b[1;2H\x1b[2P\x1b[1@", "a def"},
		{"erases", "abc\r\ndef\r\nghi\x1b[2;2H\x1b[J", "abc\nd"},
		{"another screen and back", "abc\x1b[?1049h\x1b[Hxyz\x1b[?1049l", "abc"},
		{"line drawing", "\x1b(0lqk\x1b(B|", "┼─┼|"},
		{"skips images and colors", "a\x1bPq#0~~\x1b\\\x1b[1;31mb\x1b_Gx\x1b\\c", "abc"},
		{"repeats", "=\x1b[3b", "===="},
	}
	for _, c := range cases {
		v := newVTScreen(10, 4)
		v.Write([]byte(c.in))
		if got := strings.TrimRight(strings.Join(v.lines(), "\n"), "\n"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}

	v := newVTScreen(10, 4)
	v.Write([]byte("a\r\nb\r\nc\r\nd"))
	v.resize(5, 2)
	if got := strings.Join(v.lines(), "\n"); got != "c\nd" {
		t.Errorf("after shrinking: %q", got)
	}
	v.resize(20, 3)
	v.Write([]byte("0123456789"))
	if got := strings.Join(v.lines(), "\n"); got != "c\nd0123456789\n" {
		t.Errorf("after growing: %q", got)
	}
}

func FuzzVTScreen(f *testing.F) {
	f.Add([]byte("a你\x1b[2;3H\x1b[99P\x1b[99@\x1b[5L\x1b[r\x1b[3;2r\x1b[S\x1b[T\x1b7\x1b8\x1bM\x1b[1J\x1b[X\x1b[?1049h"))
	f.Add([]byte("\x1b]7501;state=blocked:id=a/b\x07\x1b]7501;?\x1b\\\x1b]133;A\x07\x1bc"))
	f.Fuzz(func(t *testing.T, b []byte) {
		v := newVTScreen(7, 3)
		v.Write(b)
		v.resize(3, 5)
		v.Write(b)
		v.view().read()
		if len(v.programs) > maxPrograms {
			t.Fatal("too many records")
		}
	})
}

func TestProgramStatus(t *testing.T) {
	msg := "bmVlZHMgeW91" // "needs you"
	cases := []struct{ name, in, want string }{
		{"plain", "7501;state=working:app=crush", "working"},
		{"the last one counts", "7501;state=working|7501;state=done", "done"},
		{"most urgent part", "7501;state=working|7501;state=blocked:kind=permission:id=sub/1|7501;state=done:id=sub/2", "blocked"},
		{"clears a part and what is under it", "7501;state=idle|7501;state=blocked:id=sub/1|7501;state=clear:id=sub", "idle"},
		{"clears all", "7501;state=blocked|7501;state=blocked:id=a|7501;state=clear", ""},
		{"spaces and unknown keys", "7501; state = working :future=1:X=2:bad", "working"},
		{"message", "7501;state=blocked:msg=" + msg, "blocked"},
		{"unknown state", "7501;state=sleeping", ""},
		{"no state", "7501;app=x", ""},
		{"bad id", "7501;state=working:id=a//b", ""},
		{"message with a newline", "7501;state=working:msg=YQpi", ""},
		{"title too long", "7501;state=working:title=" + strings.Repeat("YWFh", 65), ""},
		{"back at the prompt", "7501;state=working|133;A", ""},
		{"a result outlives the program", "7501;state=done|133;A", "done"},
	}
	for _, c := range cases {
		v := newVTScreen(80, 24)
		for _, s := range strings.Split(c.in, "|") {
			v.Write([]byte("\x1b]" + s + "\x1b\\"))
		}
		if got, _ := v.programs.current(0); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAgentWatch(t *testing.T) {
	now := time.Unix(1000, 0)
	v := newVTScreen(80, 10)
	v.now = func() time.Time { return now }
	fg := 7
	v.foreground = func() int { return fg }
	var w agentWatch
	var typed time.Time
	step := func(after time.Duration, out string, front foreground, named bool, want protocol.AIStatus) {
		t.Helper()
		now = now.Add(after)
		v.Write([]byte(out))
		if got := w.update(v, front, named, typed); got != want {
			t.Fatalf("got %q, want %q; screen:\n%s", got, want, strings.Join(v.lines(), "\n"))
		}
	}
	agent, shell, other := foreground{id: 7, agent: true}, foreground{id: 1, atPrompt: true}, foreground{id: 8}
	const wipe = "\x1b[2J\x1b[H"

	step(0, "~ $ ", shell, false, "")
	step(time.Second, wipe+"⠋ Thinking (esc to interrupt)\r\n> ", agent, true, working)
	step(time.Second, wipe+"> ", agent, true, working) // a gap between two redraws
	step(time.Second, wipe+"⠋ Thinking (esc to interrupt)\r\n> ", agent, true, working)
	step(time.Second, wipe+"> ", agent, true, working)
	step(2*time.Second, "", agent, true, idle)
	// It ended while it worked: the shell is back, and that is worth telling once more.
	step(time.Second, wipe+"⠋ Thinking (esc to interrupt)\r\n> ", agent, true, working)
	step(time.Second, wipe+"~ $ ", shell, false, idle)
	step(time.Second, "", shell, false, idle)
	// The next program is no agent.
	step(time.Second, "make\r\ncompiling a.c", other, false, "")
	step(time.Second, "", shell, false, "")

	// A title that stopped turning doesn't mean work forever.
	fg = 9
	quiet := foreground{id: 9, agent: true}
	step(time.Second, wipe+"\x1b]0;⠋ web\x07> ", quiet, true, working)
	step(5*time.Second, "", quiet, true, working)
	step(2*time.Second, "", quiet, true, idle)

	// Nobody knows this program, but it reports.
	fg = 10
	own := foreground{id: 10}
	step(time.Second, wipe+"\x1b]0;\x07hello", own, false, "")
	step(time.Second, "\x1b]7501;state=working:app=newagent\x07", own, false, working)
	step(time.Second, "\x1b]7501;state=blocked:app=newagent\x07", own, false, approval)
	step(time.Second, "\x1b]7501;state=done:app=newagent\x07", own, false, idle)
	// Its report isn't the next program's.
	step(time.Second, "", foreground{id: 11}, false, "")

	// It says it is idle, and its screen asks something it never reported (Copilot's first question).
	fg = 13
	stale := foreground{id: 13, agent: true}
	const asks = wipe + "Do you trust the files in this folder?\r\n❯ 1. Yes\r\n  2. No\r\nenter to select · esc to cancel"
	step(time.Second, wipe+"\x1b]7501;state=idle:app=copilot\x07> ", stale, true, idle)
	step(time.Second, asks, stale, true, idle)
	step(2*time.Second, "", stale, true, approval)
	step(time.Second, wipe+"> ", stale, true, idle)
	// Once it does report questions, its word stands.
	step(time.Second, "\x1b]7501;state=blocked:app=copilot\x07", stale, true, approval)
	step(time.Second, asks+"\x1b]7501;state=idle:app=copilot\x07", stale, true, idle)
	step(5*time.Second, "", stale, true, idle)

	// An agent whose screen says nothing known works while its text keeps changing.
	fg = 12
	mute := foreground{id: 12, agent: true}
	step(time.Second, wipe+"hm", mute, true, idle)
	step(2*time.Second, " starting", mute, true, idle)
	step(2*time.Second, " up", mute, true, idle) // nobody has asked it anything
	step(2*time.Second, "", mute, true, idle)
	typed = now
	step(2*time.Second, "", mute, true, idle)
	step(2*time.Second, " a", mute, true, idle) // it may just have started
	step(2*time.Second, " b", mute, true, working)
	step(2*time.Second, "", mute, true, working)
	step(2*time.Second, "", mute, true, idle)
}
