package ptymgr

import (
	"regexp"
	"strings"

	"anyremote/internal/protocol"
)

// What an AI agent running in a terminal is doing, read from the bottom of its screen the way
// tmux session managers for coding agents do (claude-tmux, bosun-tmux, ccmanager, tmux-overmind):
//   - a yes/no question ("Do you want to proceed?", "[y/n]", "❯ 1. Yes") — waiting for approval;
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
	"do you want to allow", "would you like to run", "allow this command", "approve this", "waiting for approval",
	"waiting for your approval", "[y/n]", "(y/n)", "[y/n/", "❯ 1. yes", "› 1. yes", "> 1. yes", "allow once", "yes, allow",
	"是否继续", "是否允许", "需要你确认",
}

var workingPhrases = []string{
	"esc to interrupt", "ctrl+c to interrupt", "ctrl-c to interrupt", "esc to cancel", "(esc to", "press esc to stop",
	"working (", "thinking…", "thinking...", "generating…", "generating...", "running…",
	"按 esc 中断", "正在思考",
}

const spinnerRunes = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏⠁⠂⠄⡀⢀⠠⠐⠈✻✽✶✳✢·◐◓◑◒"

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
