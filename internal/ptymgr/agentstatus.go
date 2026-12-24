package ptymgr

import (
	"hash/fnv"
	"regexp"
	"strings"
	"time"
	"unicode"

	"anyremote/internal/protocol"
)

// What an AI agent in a terminal is doing. In order of trust:
//   - what it reports itself (OSC 7501, programstatus.go);
//   - its window title, where that says so;
//   - its screen (vtscreen.go), read the way tmux session managers for coding agents do (ccmanager,
//     agent-deck, claude-squad): a menu or yes/no question where the input box usually is means it
//     waits for the user; a status line with a spinner or "esc to interrupt" means it works;
//   - for an agent none of whose signs are known, whether its text keeps changing.
//
// The rules look for the shape of a question or status line, not for one agent's words, so that an
// agent nobody has heard of yet is mostly read right too.

const (
	// A title's spinner counts only while it turns.
	spinnerFresh = 3 * time.Second
	// Agents blank their status line for a moment while they redraw: idle has to last this long.
	idleSettles = 1500 * time.Millisecond
)

// screenView is what there is to read of a terminal.
type screenView struct {
	lines    []string
	title    string
	titleAge time.Duration
	busy     bool // a progress bar is showing (OSC 9;4)
}

// reading is what the screen says. known: something on it said so, where idle is otherwise only the
// absence of signs. agent: it can only be an agent's.
type reading struct {
	status protocol.AIStatus
	known  bool
	agent  bool
}

func (v *vtScreen) view() screenView {
	return screenView{lines: v.lines(), title: v.title, titleAge: v.now().Sub(v.titleAt), busy: v.busy}
}

const (
	titleSpinners = "◐◓◑◒◴◷◶◵"
	dotSpinners   = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏⠁⠂⠄⡀⢀⠠⠐⠈⣾⣽⣻⢿⡿⣟⣯⣷" +
		"🌑🌒🌓🌔🌕🌖🌗🌘" // Kimi
	// Glyphs that agents turn in front of what they're doing ("✻ Thinking…"). Some also mark finished
	// steps, so the words after them have to say that something is going on.
	starSpinners = "✻✽✶✳✢✺✹✸✷✴·•∙*∗⬡⬢◐◓◑◒◴◷◶◵⏺●○■□▪▫∴"
	// What stands before the chosen line of a menu, and before what is typed into an input box.
	pointers = "❯›>▶►→◉➤▸➜●"
	prompts  = "❯›>"
)

var (
	interruptRe = regexp.MustCompile(`(?i)\b(esc|escape|ctrl[+-]c|⌃c)( twice| again)?( to)? (interrupt|stop|abort|cancel)\b|按 ?esc ?(键)?(中断|取消|停止)|press up to edit queued messages`)
	// A question's own key hints, which may also say "esc to cancel".
	answerRe = regexp.MustCompile(`(?i)\b(enter|return)( to|:)? (confirm|select|choose|approve|accept|allow)\b|[↵⏎] ?(to )?(confirm|select|approve)\b|\b(enter|return) to submit\b.*\besc\b|confirm with .*\benter\b|esc (dismiss|to dismiss|to reject)\b|回车(键)?(确认|选择)|\d/\d:select\b`)
	// A list of the keys there are, such as Pi's under its logo.
	helpRe = regexp.MustCompile(`(?i)\bclear/exit\b`)
	// The agent itself starting up: nobody waits for a result.
	startingRe = regexp.MustCompile(`(?i)^(initializing|starting (up|mcp)|connecting to mcp|loading extensions)\b`)
	doingRe    = regexp.MustCompile(`(?i)^\S*ing\b.*(…|\.\.)|^(正在|思考中|生成中)|\(\d+[hms][^)]*(tokens|esc)`)
	statusRe   = regexp.MustCompile(`(?i)^(thinking|working|generating|processing|analyzing|reasoning|building tool call|waiting for (response|tool response|model|\S+/\S+|claude|gpt|gemini|deepseek)\S*)\b[^.…]{0,40}(…|\.\.|\(\d+|$)|^(正在|思考中)`)
	numberRe   = regexp.MustCompile(`^[\[(]?(\d{1,2})[.):\]]\s*\S`)
	choiceRe   = regexp.MustCompile(`(?i)^([\[(]?\d{1,2}[.):\]]\s*)?(yes|no|allow|deny|approve|reject|accept|decline|trust|don'?t|do not|always|never|proceed|continue|run|skip|keep|exit|abort)\b|^([\[(]?\d{1,2}[.):\]]\s*)?(是|否|允许|拒绝|同意|取消|始终|总是|信任|不信任|继续|确认|仅此一次)`)
	buttonRe   = regexp.MustCompile(`\b(Allow|Approve|Accept|Yes)\b.{0,60}\b(Deny|Reject|Decline|No)\b|允许.{0,30}拒绝`)
	// A question on the last line, which leaves no input box below it.
	lastRe  = regexp.MustCompile(`(?i)^(do you (want|trust)|would you like|are you sure|allow|proceed|continue|confirm|approve|apply|accept|run|execute|overwrite)\b.*\?\s*([\[(].*[\])])?:?$|^(是否|要不要|确认|允许).*[?？]$`)
	yesNoRe = regexp.MustCompile(`(?i)[\[(]y(es)?/n(o)?(/[^\])]*)?[\])]|\(y\)es ?/ ?\(n\)o|\[y\]es\b.*\[n\]o\b|\(y\) \(enter\)|\((esc or )?n( or esc)?\)$`)
)

// Questions of agents that the shapes above don't cover, or not on every screen size.
var questionPhrases = []string{
	"permission required", "waiting for user confirmation", "waiting for approval", "waiting for your approval",
	"let cline use this tool", "permission: pending", "ask_user: pending", "waiting on answers for",
	"waiting on plan approval", "enter to submit answer", "tell claude what to do differently",
	"tell codex what to do differently", "reject & propose changes", "blocked:kind=", "press enter to confirm",
	"run this command?", "allow this command?", "approve this command?", "allow execution of", "apply this change?",
	"等待批准", "等待确认", "需要你确认", "是否允许", "是否执行",
}

// Hints only an agent's screen shows while it waits for a message.
var idleAgentHints = []string{
	"? for shortcuts", "ask codex", "type your message", "claude code", "gemini cli",
	"opencode", "qwen code", "kimi cli", "cursor agent", "send a message", "ask anything",
}

// readTitle reads a window title; "" when it says nothing about what the program is doing.
func readTitle(title string, age time.Duration) (st protocol.AIStatus, agent bool) {
	t := strings.TrimSpace(title)
	low := strings.ToLower(t)
	first := []rune(t + " ")[0]
	switch {
	// Codex: "[ ! ] Action Required | folder", for every kind of question. Gemini: "✋  Action Required (folder)".
	case strings.HasPrefix(low, "[ ! ] action required"), strings.HasPrefix(low, "[ . ] action required"),
		first == '✋' && strings.Contains(low, "action required"):
		return protocol.AIApproval, true
	case (first == '✦' || first == '⏲') && strings.Contains(low, "working"): // Gemini
		return protocol.AIWorking, true
	case first >= 0x2801 && first <= 0x28ff, strings.ContainsRune(titleSpinners, first):
		if age <= spinnerFresh {
			return protocol.AIWorking, true
		}
		return "", true
	case first == '✳', first == '◇' && strings.Contains(low, "ready"):
		// Claude Code's mark while it does nothing (it looks like its spinner, but isn't), and Gemini's. The
		// same Claude title stays while it asks something, so the screen still has to be read.
		return "", true
	}
	return "", false
}

// screenRow is a line of the screen without the frame drawn around it.
type screenRow struct {
	text    string
	pointer bool // it began with a pointer, now cut off
	prompt  bool // the pointer may be an input box's
	rule    bool // a line across, such as an input box's border
	boxed   bool // inside a frame, or a frame's last line
}

const frameRunes = "│┃║|▌▐█░▒▓╭╮╰╯┌┐└┘├┤─━═╌┄ \u00a0"

func screenRows(lines []string, n int) []screenRow {
	var rows []screenRow
	for i := len(lines) - 1; i >= 0 && len(rows) < n; i-- {
		raw := strings.TrimSpace(lines[i])
		if raw == "" {
			continue
		}
		text := strings.Trim(raw, frameRunes)
		if text == "" {
			if strings.ContainsAny(raw, "─━═╌┄") {
				rows = append(rows, screenRow{rule: true, boxed: strings.ContainsAny(raw, "╰└")})
			}
			continue
		}
		r := []rune(text)
		row := screenRow{text: text, boxed: strings.HasSuffix(raw, "│") || strings.HasSuffix(raw, "┃")}
		if strings.ContainsRune(pointers, r[0]) && (len(r) == 1 || unicode.IsSpace(r[1])) {
			row.pointer, row.prompt = true, strings.ContainsRune(prompts, r[0])
			row.text = strings.TrimSpace(string(r[1:]))
		} else if rest := strings.TrimSpace(string(r[1:])); strings.ContainsRune("○◯", r[0]) && choiceRe.MatchString(rest) {
			row.text = rest // an option that isn't chosen
		}
		rows = append(rows, row)
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows
}

func isOption(r screenRow) bool { return numberRe.MatchString(r.text) || choiceRe.MatchString(r.text) }

// asks reports whether the screen ends in a question. Questions take the place of the input box, so
// one with an input box below it is history, or something the agent merely wrote.
func asks(rows []screenRow) bool {
	open := func(i int) bool {
		for _, r := range rows[i+1:] {
			if r.prompt && !isOption(r) || strings.Contains(r.text, "? for shortcuts") {
				return false
			}
		}
		return true
	}
	joined := func(from, to int) string { // narrow screens break sentences anywhere
		var b strings.Builder
		for _, r := range rows[max(0, from):min(len(rows), to)] {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(r.text)
		}
		return b.String()
	}
	n := len(rows)
	// A dialog over the rest of the screen, input box included (Crush): framed key hints.
	dialog := func(i int) bool {
		return rows[i].boxed && i+1 < n && rows[i+1].rule && rows[i+1].boxed
	}
	// Key hints under a question.
	for i := max(0, n-8); i < n; i++ {
		if i >= n-6 && answerRe.MatchString(joined(i, i+2)) && open(i) || answerRe.MatchString(rows[i].text) && dialog(i) {
			return true
		}
	}
	// A menu: a chosen option and another one near it.
	for i := n - 1; i >= 0; i-- {
		if !rows[i].pointer || !isOption(rows[i]) {
			continue
		}
		other := -1
		for _, step := range []int{1, -1} {
			for j := i + step; j >= 0 && j < n && (j-i)*step <= 6 && !rows[j].rule; j += step {
				if !rows[j].prompt && isOption(rows[j]) && numberRe.MatchString(rows[j].text) == numberRe.MatchString(rows[i].text) {
					other = max(other, j)
					break
				}
			}
		}
		if other < 0 || !open(max(i, other)) {
			break
		}
		if choiceRe.MatchString(rows[i].text) || strings.ContainsAny(joined(i-8, i), "?？") {
			return true
		}
		break
	}
	// Buttons in a row: "Allow   Allow for session   Deny".
	for i := max(0, n-8); i < n; i++ {
		if t := rows[i].text; len([]rune(t)) <= 90 && buttonRe.MatchString(t) && !strings.ContainsAny(t, ".,;。，") && open(i) {
			return true
		}
	}
	if n > 0 && (yesNoRe.MatchString(joined(n-2, n)) || !rows[n-1].pointer && lastRe.MatchString(rows[n-1].text)) {
		return true
	}
	tail := strings.ToLower(joined(n-10, n))
	for _, p := range questionPhrases {
		if i := strings.LastIndex(tail, p); i >= 0 {
			// Find the row it ends in, to see what is below.
			for j := max(0, n-10); j < n; j++ {
				if len(strings.ToLower(joined(n-10, j+1))) >= i+len(p) {
					if open(j) {
						return true
					}
					break
				}
			}
		}
	}
	return false
}

// works reports whether a status line near the bottom says that something is going on.
func works(rows []screenRow) (working, agent bool) {
	var near []screenRow // the last lines that say something
	for i := len(rows) - 1; i >= 0 && len(near) < 9; i-- {
		if strings.IndexFunc(rows[i].text, unicode.IsLetter) >= 0 {
			near = append(near, rows[i])
		}
	}
	for i, r := range near {
		if helpRe.MatchString(r.text) {
			continue
		}
		text := r.text
		if i > 0 && !helpRe.MatchString(near[i-1].text) { // near runs upwards: the next line down may hold the rest of a wrapped hint
			text += " " + near[i-1].text
		}
		if interruptRe.MatchString(text) && !answerRe.MatchString(text) || strings.Contains(strings.ToLower(r.text), "esc interrupt") {
			return true, true
		}
	}
	for _, r := range near {
		if r.prompt {
			continue
		}
		rs := []rune(r.text)
		rest := strings.TrimSpace(string(rs[1:]))
		spaced := len(rs) > 2 && unicode.IsSpace(rs[1])
		if startingRe.MatchString(rest) || startingRe.MatchString(r.text) {
			continue
		}
		switch {
		case spaced && strings.ContainsRune(dotSpinners, rs[0]):
			return true, false
		case spaced && strings.ContainsRune(starSpinners, rs[0]) && doingRe.MatchString(rest), r.pointer && doingRe.MatchString(r.text):
			return true, false
		case statusRe.MatchString(r.text):
			return true, false
		}
	}
	return false, false
}

// read says what the screen shows an agent doing.
func (v screenView) read() reading {
	st, agent := readTitle(v.title, v.titleAge)
	if st != "" {
		return reading{st, true, true}
	}
	rows := screenRows(v.lines, 26)
	if asks(rows) {
		return reading{protocol.AIApproval, true, agent}
	}
	if working, sure := works(rows); working {
		return reading{protocol.AIWorking, true, agent || sure}
	}
	if v.busy {
		return reading{protocol.AIWorking, true, agent}
	}
	return reading{protocol.AIIdle, false, agent}
}

// showsAgent reports whether a remote or multiplexed terminal (ssh, tmux) shows an agent waiting for a
// message rather than a shell.
func (v screenView) showsAgent(altScreen bool) bool {
	if v.atShellPrompt() {
		return false
	}
	low := strings.ToLower(v.title)
	for _, h := range []string{"claude", "codex", "gemini", "opencode", "aider", "qwen", "kimi", "goose", "crush", "amp"} {
		if strings.Contains(low, h) {
			return true
		}
	}
	rows := screenRows(v.lines, 10)
	pointer := false
	for _, r := range rows {
		low := strings.ToLower(r.text)
		for _, h := range idleAgentHints {
			if strings.Contains(low, h) {
				return true
			}
		}
		pointer = pointer || r.prompt
	}
	return altScreen && pointer
}

// atShellPrompt reports whether the last line is a shell's prompt with nothing after it.
func (v screenView) atShellPrompt() bool {
	for i := len(v.lines) - 1; i >= 0; i-- {
		last := strings.TrimSpace(v.lines[i])
		if last == "" {
			continue
		}
		return strings.ContainsAny(last[len(last)-1:], "$%#") && strings.ContainsAny(last, "@~/")
	}
	return true
}

// words is a fingerprint of the letters and digits on screen: it changes as an agent writes or counts
// seconds, and not with a blinking cursor or an animated logo.
func (v screenView) words() uint64 {
	h := fnv.New64a()
	for _, ln := range v.lines {
		for _, r := range ln {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				_, _ = h.Write([]byte(string(r)))
			}
		}
	}
	return h.Sum64()
}

// agentWatch follows one terminal's agent from reading to reading.
type agentWatch struct {
	fg         int       // the program that the rest is about
	agent      bool      // it is an agent, by its name or its screen; some rename their process later (Kimi)
	since      time.Time // it has been in front since then
	recognised bool      // its screen or title has said "working" or asked something: no need to guess
	status     protocol.AIStatus
	quietSince time.Time // it has looked idle since then, after working
	otherSince time.Time // the screen has said something else than the program's reports since then

	words   uint64
	wordsAt time.Time
	changes int // readings in a row, a second apart, in which it had changed

	finished   bool // it worked, and then ended: the shell is back
	atPrompt   bool
	promptSeen time.Time
}

// update works out the status from the screen and what is in front of the terminal. named: an agent
// was started here, or runs in front now. Call it with the session locked.
func (w *agentWatch) update(v *vtScreen, front foreground, named bool, lastInput time.Time) protocol.AIStatus {
	now := v.now()
	view := v.view()
	if front.remote && !v.onAlt && view.atShellPrompt() {
		front.atPrompt = true // the far end's shell
	}
	if front.atPrompt {
		if !w.atPrompt {
			w.finished = w.status == protocol.AIWorking || w.status == protocol.AIApproval
			v.programs.backAtPrompt()
			v.busy = false
		}
		done := w.finished
		if st, _ := v.programs.current(0); st == "done" || st == "error" {
			done = true
		}
		*w = agentWatch{atPrompt: true, promptSeen: now, finished: done}
		if done {
			return protocol.AIIdle // until the next program: a phone can still show that it finished
		}
		return ""
	}
	if w.atPrompt || w.fg != front.id {
		if w.atPrompt { // what the last program left behind isn't the new one's
			for k, r := range v.programs {
				if r.at.Before(w.promptSeen) && (r.fg == 0 || front.remote) {
					delete(v.programs, k)
				}
			}
		}
		*w = agentWatch{fg: front.id, since: now}
	}
	w.agent = w.agent || named

	if st, app := v.programs.current(front.id); st != "" {
		w.quietSince, w.recognised = time.Time{}, true
		switch st {
		case "working":
			w.status = protocol.AIWorking
		case "blocked":
			w.status = protocol.AIApproval
		case "idle":
			// Any program may say that it is idle, such as an editor.
			if !w.agent && !knownAgentBins[app] && w.status == "" {
				return ""
			}
			w.status = protocol.AIIdle
		default:
			w.status = protocol.AIIdle
		}
		// The screen overrules a program that has never reported this kind of thing.
		r := view.read()
		if w.status != protocol.AIApproval && (r.status == protocol.AIApproval && !v.said.blocked ||
			r.status == protocol.AIWorking && !v.said.working) {
			if w.otherSince.IsZero() {
				w.otherSince = now
			}
			if now.Sub(w.otherSince) >= idleSettles {
				w.status = r.status
			}
		} else {
			w.otherSince = time.Time{}
		}
		return w.status
	}

	r := view.read()
	w.agent = w.agent || r.agent
	if !w.agent && !(front.remote && (r.known || view.showsAgent(v.onAlt))) {
		w.status = ""
		return ""
	}
	w.recognised = w.recognised || r.known || r.agent
	if words := view.words(); now.Sub(w.wordsAt) >= time.Second {
		if !w.wordsAt.IsZero() && words != w.words {
			w.changes++
		} else {
			w.changes = 0
		}
		w.words, w.wordsAt = words, now
	}
	st := r.status
	if st == protocol.AIIdle && !w.recognised && w.changes >= 2 && // once is a program starting up
		lastInput.After(w.since) && now.Sub(lastInput) > 3*time.Second {
		st = protocol.AIWorking
	}
	if st == protocol.AIIdle && w.status != "" && w.status != protocol.AIIdle {
		if w.quietSince.IsZero() {
			w.quietSince = now
		}
		if now.Sub(w.quietSince) < idleSettles {
			return w.status
		}
	}
	w.quietSince = time.Time{}
	w.status = st
	return st
}
