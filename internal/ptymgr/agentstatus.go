package ptymgr

import (
	"regexp"
	"strings"

	"anyremote/internal/protocol"
)

// What an AI agent running in a terminal is doing, read from the bottom of its screen the way
// tmux session managers for coding agents do (claude-tmux, bosun-tmux, ccmanager, tmux-overmind):
//   - a yes/no question ("Do you want to proceed?", "[y/n]", "❯ 1. Yes"), or a window title that
//     says so (Codex) — waiting for approval;
//   - "esc to interrupt" / "ctrl+c to interrupt", or a spinner in the screen or the window title
//     — working;
//   - otherwise its input prompt is waiting for the next message — idle.

var (
	oscRe = regexp.MustCompile("\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)")
	csiRe = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]|\x1b[()][0-9A-Za-z]|\x1b[=>78]")
	// The title an agent sets (OSC 0/2): Claude Code puts a spinner in it while it works.
	titleRe = regexp.MustCompile("\x1b\\][02];([^\x07\x1b]*)(?:\x07|\x1b\\\\)")
)

var approvalPhrases = []string{
	"do you want to proceed", "do you want to make this edit", "do you want to create", "do you want to run",
	"do you want to allow", "would you like to run", "allow this command", "allow command", "allow execution",
	"allow tool", "approve this", "approve command", "run shell command?", "execute command?", "apply edit?",
	"waiting for approval", "waiting for your approval", "press enter to confirm", "y to approve",
	"[y/n]", "(y/n)", "[y/n/", "(y/n/", "❯ 1. yes", "› 1. yes", "> 1. yes", "allow once", "yes, allow",
	"是否继续", "是否允许", "是否执行", "允许执行", "确认运行", "需要你确认",
}

var workingPhrases = []string{
	"esc to interrupt", "ctrl+c to interrupt", "ctrl-c to interrupt", "ctrl+c to cancel", "ctrl+c to stop",
	"esc to cancel", "esc to stop", "(esc to", "press esc to stop", "press esc to cancel",
	"working (", "working…", "working...", "thinking…", "thinking...", "generating…", "generating...",
	"running…", "analyzing…", "analyzing...",
	"按 esc 中断", "按 esc 取消", "正在思考", "正在生成", "正在分析", "正在执行",
}

var idleAgentHints = []string{
	"? for shortcuts", "ask codex", "type your message", "claude code", "gemini cli",
	"opencode", "qwen code", "kimi cli", "cursor agent", "send a message",
}

const spinnerRunes = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏⠁⠂⠄⡀⢀⠠⠐⠈✻✽✶✳✢·◐◓◑◒"

// asksInTitle reports whether the title says that the agent waits for an answer. Codex's does, for
// every kind of question, blinking between "[ ! ] Action Required | folder" and "[ . ] …". The
// question itself can't be relied on: Codex draws it word by word, and the redraws while it waits
// push it out of the output that is looked at within some ten seconds.
func asksInTitle(title string) bool {
	t := strings.TrimSpace(title)
	return strings.HasPrefix(t, "[ ! ] Action Required") || strings.HasPrefix(t, "[ . ] Action Required")
}

// screenLines turns raw terminal output into its last lines of plain text, roughly as shown
// (escape sequences dropped, a carriage return overwriting the line).
func screenLines(raw []byte, n int) (lines []string, title string) {
	s := string(raw)
	if m := titleRe.FindAllStringSubmatch(s, -1); len(m) > 0 {
		title = m[len(m)-1][1]
	}
	s = oscRe.ReplaceAllString(s, "")
	s = csiRe.ReplaceAllString(s, "\n") // cursor moves usually mean a new line on a redrawn screen
	for _, ln := range strings.Split(s, "\n") {
		if i := strings.LastIndex(ln, "\r"); i >= 0 && i < len(ln)-1 {
			ln = ln[i+1:]
		}
		ln = strings.TrimSpace(strings.Trim(ln, "\r"))
		if ln != "" {
			lines = append(lines, ln)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, title
}

// ClassifyAgentScreen reads the end of an agent's terminal output. known is false when nothing
// on screen looks like an agent's (a plain shell): then idle can't be told from "not an agent".
func ClassifyAgentScreen(raw []byte) (status protocol.AIStatus, known bool) {
	lines, title := screenLines(raw, 30)
	if asksInTitle(title) {
		return protocol.AIApproval, true
	}
	text := strings.ToLower(strings.Join(lines, "\n"))
	for _, p := range approvalPhrases {
		if strings.Contains(text, p) {
			return protocol.AIApproval, true
		}
	}
	// Only the last few lines say what's happening now; a spinner further up is history.
	recent := lines
	if len(recent) > 8 {
		recent = recent[len(recent)-8:]
	}
	low := strings.ToLower(strings.Join(recent, "\n"))
	for _, p := range workingPhrases {
		if strings.Contains(low, p) {
			return protocol.AIWorking, true
		}
	}
	if title != "" && strings.ContainsAny(strings.TrimSpace(title)[:min(len(strings.TrimSpace(title)), 8)], spinnerRunes) {
		return protocol.AIWorking, true
	}
	for _, ln := range recent {
		if r := []rune(ln); len(r) > 0 && strings.ContainsRune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏", r[0]) {
			return protocol.AIWorking, true
		}
	}
	return protocol.AIIdle, false
}

// ScreenShowsAgent reports whether a remote/multiplexed terminal screen (e.g. ssh or tmux)
// currently displays an active AI agent TUI rather than a plain shell prompt.
func ScreenShowsAgent(raw []byte, altScreen bool) bool {
	lines, title := screenLines(raw, 16)
	lowTitle := strings.ToLower(strings.TrimSpace(title))
	for _, h := range []string{"claude", "codex", "gemini", "opencode", "aider", "qwen", "kimi", "goose", "crush", "amp"} {
		if strings.Contains(lowTitle, h) {
			if !looksLikeShellPrompt(lines) {
				return true
			}
		}
	}
	if len(lines) == 0 || looksLikeShellPrompt(lines) {
		return false
	}
	recent := lines
	if len(recent) > 8 {
		recent = recent[len(recent)-8:]
	}
	low := strings.ToLower(strings.Join(recent, "\n"))
	for _, h := range idleAgentHints {
		if strings.Contains(low, h) {
			return true
		}
	}
	return altScreen && strings.ContainsAny(low, "╭╰❯›▌")
}

func looksLikeShellPrompt(lines []string) bool {
	if len(lines) == 0 {
		return false
	}
	last := strings.TrimSpace(lines[len(lines)-1])
	for _, sfx := range []string{"$", "%", "#"} {
		if strings.HasSuffix(last, sfx) && (strings.Contains(last, "@") || strings.Contains(last, "~") || strings.Contains(last, "/")) {
			return true
		}
	}
	return false
}
