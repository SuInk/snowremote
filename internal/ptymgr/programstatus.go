package ptymgr

import (
	"encoding/base64"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The Program Status Protocol, OSC 7501: a program says itself whether it is working, waiting for the
// user or done. Claude Code, Codex, Crush, Pi and Mistral Vibe do, as may any other program.
// https://www.superlogical.com/rex/docs/build/program-status (revision 0.4)

// programReply answers a program that asks whether the protocol is understood.
const programReply = "\x1b]7501;?\x1b\\"

const maxPrograms = 64

// programRecord is the last report under one id. A program's parts report under ids of their own.
type programRecord struct {
	state string // idle, working, done, blocked or error
	app   string
	fg    int // the program in front when it arrived (its process group); 0 when that isn't known
	at    time.Time
}

type programTable map[string]programRecord

// saidStates is which states a program has reported since it started. Not all report everything:
// Copilot CLI 1.0 stays "idle" while it asks whether to trust the folder, and while the first message
// waits to be sent.
type saidStates struct {
	fg               int
	working, blocked bool
}

func (s *saidStates) note(state string, fg int) {
	if s.fg != fg {
		*s = saidStates{fg: fg}
	}
	s.working = s.working || state == "working" || state == "blocked"
	s.blocked = s.blocked || state == "blocked"
}

var (
	programKeyRe   = regexp.MustCompile(`^[a-z]+$`)
	programValueRe = regexp.MustCompile(`^[A-Za-z0-9_.,+/=-]*$`)
	programIDRe    = regexp.MustCompile(`^[A-Za-z0-9_.+-]{1,32}(/[A-Za-z0-9_.+-]{1,32}){0,7}$`)
	programAppRe   = regexp.MustCompile(`^[A-Za-z0-9_.+-]{1,32}$`)
)

// report applies the body of one sequence and returns its state. One that breaks the protocol's
// limits changes nothing.
func (t *programTable) report(body string, fg int, at time.Time) string {
	keys := map[string]string{}
	for _, pair := range strings.Split(body, ":") {
		k, val, ok := strings.Cut(pair, "=")
		k, val = strings.TrimSpace(k), strings.TrimSpace(val)
		if len(k) > 16 {
			return ""
		}
		if ok && programKeyRe.MatchString(k) && programValueRe.MatchString(val) {
			keys[k] = val
		}
	}
	if !programText(keys["msg"], 2732, 2048) || !programText(keys["title"], 256, 192) || len(keys["app"]) > 32 {
		return ""
	}
	id, hasID := keys["id"]
	if hasID && (len(id) > 128 || !programIDRe.MatchString(id)) {
		return ""
	}
	switch state := keys["state"]; state {
	case "clear":
		t.clear(id)
		return state
	case "idle", "working", "done", "blocked", "error":
		if *t == nil {
			*t = programTable{}
		}
		if _, ok := (*t)[id]; !ok && len(*t) >= maxPrograms {
			t.dropOldest()
		}
		app := keys["app"]
		if !programAppRe.MatchString(app) {
			app = ""
		}
		(*t)[id] = programRecord{state: state, app: app, fg: fg, at: at}
		return state
	}
	return ""
}

// programText says whether a msg or title may be used: base64 of text without control characters.
func programText(s string, maxEncoded, maxDecoded int) bool {
	if len(s) > maxEncoded {
		return false
	}
	b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
	return err == nil && len(b) <= maxDecoded && utf8.Valid(b) && strings.IndexFunc(string(b), unicode.IsControl) < 0
}

// clear removes id and everything beneath it; "" is everything.
func (t *programTable) clear(id string) {
	for k := range *t {
		if id == "" || k == id || strings.HasPrefix(k, id+"/") {
			delete(*t, k)
		}
	}
}

func (t *programTable) dropOldest() {
	oldest := ""
	first := true
	for k, r := range *t {
		if first || r.at.Before((*t)[oldest].at) {
			oldest, first = k, false
		}
	}
	delete(*t, oldest)
}

// backAtPrompt forgets what was only true while the program ran. What it finished stays to be found.
func (t *programTable) backAtPrompt() {
	for k, r := range *t {
		if r.state != "done" && r.state != "error" {
			delete(*t, k)
		}
	}
}

// current is what matters most of what the program in front (fg) reports: waiting for the user, then
// working, then a result, then idle. Reports that an earlier program left behind don't count.
func (t programTable) current(fg int) (state, app string) {
	rank := map[string]int{"idle": 1, "done": 2, "error": 3, "working": 4, "blocked": 5}
	for _, r := range t {
		if fg != 0 && r.fg != 0 && r.fg != fg {
			continue
		}
		if rank[r.state] > rank[state] {
			state = r.state
		}
		if app == "" {
			app = r.app
		}
	}
	return state, app
}
