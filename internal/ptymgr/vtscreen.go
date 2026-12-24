package ptymgr

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/width"
)

// vtScreen is the text a terminal shows, worked out from the program's output: what an agent asks or
// does is read from it. Agents redraw single words and characters wherever they changed, so the
// output itself doesn't contain the sentences on screen. Colors and scrollback are left out.
type vtScreen struct {
	cols, rows int
	main, alt  [][]rune // cells: 0 is empty, wideTail the second half of a wide character
	onAlt      bool
	x, y       int
	wrapNext   bool // the last column was just written: the next character goes to the next line
	top, bot   int  // scroll region, inclusive
	saved      [2]vtCursor
	last       rune // for REP
	g          [2]bool
	shift      int // which of g is in use; true there means DEC line drawing

	bracketedPaste bool // DECSET 2004 is on

	title   string
	titleAt time.Time // when it last changed: a spinner in it that no longer turns says nothing
	busy    bool      // OSC 9;4 progress is showing

	programs programTable // OSC 7501
	said     saidStates
	probed   bool // a program asked whether OSC 7501 is understood; the reader answers
	// foreground identifies the program in front when a report arrives. It may be nil.
	foreground func() int
	now        func() time.Time

	state vtState
	part  []byte // an unfinished UTF-8 character
	seq   []byte // the CSI or OSC being read
	long  bool   // seq outgrew maxSeq and is ignored
}

type vtCursor struct{ x, y int }

type vtState int

const (
	vtGround vtState = iota
	vtEsc
	vtCharset0
	vtCharset1
	vtEscSkip // the last byte of an escape sequence nothing here uses
	vtCSI
	vtOSC
	vtOSCEsc
	vtString // DCS, APC, PM and SOS: skipped up to their end
	vtStringEsc
)

const (
	wideTail  = rune(-1)
	maxSeq    = 4096
	maxVTSize = 1000
)

func newVTScreen(cols, rows int) *vtScreen {
	v := &vtScreen{now: time.Now}
	v.cols, v.rows = clampSize(cols, 120), clampSize(rows, 36)
	v.reset()
	return v
}

func clampSize(n, or int) int {
	if n <= 0 {
		return or
	}
	return min(max(n, 2), maxVTSize)
}

func (v *vtScreen) reset() {
	v.main, v.alt = blankRows(v.cols, v.rows), blankRows(v.cols, v.rows)
	v.onAlt, v.wrapNext, v.bracketedPaste, v.busy = false, false, false, false
	v.x, v.y, v.top, v.bot = 0, 0, 0, v.rows-1
	v.saved, v.g, v.shift, v.last = [2]vtCursor{}, [2]bool{}, 0, 0
	v.programs.clear("")
}

func blankRows(cols, rows int) [][]rune {
	g := make([][]rune, rows)
	for i := range g {
		g[i] = make([]rune, cols)
	}
	return g
}

func (v *vtScreen) grid() [][]rune {
	if v.onAlt {
		return v.alt
	}
	return v.main
}

// resize keeps what fits. Programs redraw themselves when their terminal changes size.
func (v *vtScreen) resize(cols, rows int) {
	cols, rows = clampSize(cols, v.cols), clampSize(rows, v.rows)
	if cols == v.cols && rows == v.rows {
		return
	}
	drop := max(0, v.y-(rows-1)) // the cursor's line stays: lines go from the top
	fit := func(old [][]rune) [][]rune {
		g := blankRows(cols, rows)
		for i := range g {
			if i+drop < len(old) {
				copy(g[i], old[i+drop])
			}
		}
		return g
	}
	v.main, v.alt = fit(v.main), fit(v.alt)
	v.cols, v.rows = cols, rows
	v.top, v.bot, v.wrapNext = 0, rows-1, false
	v.x, v.y = min(v.x, cols-1), v.y-drop
}

// lines is the screen's text, a line per row.
func (v *vtScreen) lines() []string {
	out := make([]string, 0, v.rows)
	var b strings.Builder
	for _, row := range v.grid() {
		b.Reset()
		for _, r := range row {
			switch r {
			case wideTail:
			case 0:
				b.WriteByte(' ')
			default:
				b.WriteRune(r)
			}
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return out
}

// Write takes the program's next output, cut anywhere.
func (v *vtScreen) Write(p []byte) {
	for _, c := range p {
		v.feed(c)
	}
}

func (v *vtScreen) feed(c byte) {
	switch v.state {
	case vtGround:
		v.ground(c)
	case vtEsc:
		v.escape(c)
	case vtCharset0, vtCharset1:
		v.g[int(v.state-vtCharset0)] = c == '0'
		v.state = vtGround
	case vtEscSkip:
		v.state = vtGround
	case vtCSI:
		switch {
		case c == 0x1b:
			v.state = vtEsc
		case c == 0x18 || c == 0x1a:
			v.state = vtGround
		case c < 0x20:
			v.control(c)
		case c >= 0x40 && c <= 0x7e:
			v.state = vtGround
			if !v.long {
				v.csi(string(v.seq), c)
			}
		default:
			v.collect(c)
		}
	case vtOSC, vtOSCEsc:
		switch {
		case v.state == vtOSCEsc:
			if v.finishOSC(); c != '\\' {
				v.escape(c)
			}
		case c == 0x07:
			v.finishOSC()
		case c == 0x1b:
			v.state = vtOSCEsc
		case c == 0x18 || c == 0x1a:
			v.state = vtGround
		default:
			v.collect(c)
		}
	case vtString:
		switch c {
		case 0x1b:
			v.state = vtStringEsc
		case 0x18, 0x1a:
			v.state = vtGround
		}
	case vtStringEsc:
		if c == '\\' {
			v.state = vtGround
		} else if c != 0x1b {
			v.state = vtString
		}
	}
}

func (v *vtScreen) collect(c byte) {
	if len(v.seq) >= maxSeq {
		v.long = true
		return
	}
	v.seq = append(v.seq, c)
}

func (v *vtScreen) ground(c byte) {
	if len(v.part) > 0 || c >= utf8.RuneSelf {
		if c < utf8.RuneSelf { // the character was cut short
			v.part = v.part[:0]
			v.ground(c)
			return
		}
		if len(v.part) > 0 && utf8.RuneStart(c) {
			v.part = v.part[:0]
		}
		v.part = append(v.part, c)
		if utf8.FullRune(v.part) {
			r, _ := utf8.DecodeRune(v.part)
			v.part = v.part[:0]
			v.print(r)
		}
		return
	}
	switch {
	case c == 0x1b:
		v.state = vtEsc
	case c < 0x20 || c == 0x7f:
		v.control(c)
	default:
		v.print(rune(c))
	}
}

func (v *vtScreen) control(c byte) {
	switch c {
	case '\b':
		v.x, v.wrapNext = max(0, v.x-1), false
	case '\t':
		v.x, v.wrapNext = min(v.cols-1, (v.x/8+1)*8), false
	case '\n', '\v', '\f':
		v.index()
	case '\r':
		v.x, v.wrapNext = 0, false
	case 0x0e, 0x0f: // SO, SI
		v.shift = int(0x0f - c)
	}
}

func (v *vtScreen) escape(c byte) {
	v.state = vtGround
	switch c {
	case 0x1b:
		v.state = vtEsc
	case '[':
		v.state, v.seq, v.long = vtCSI, v.seq[:0], false
	case ']':
		v.state, v.seq, v.long = vtOSC, v.seq[:0], false
	case 'P', 'X', '^', '_':
		v.state = vtString
	case '(':
		v.state = vtCharset0
	case ')':
		v.state = vtCharset1
	case '*', '+', '-', '.', '/', '#', '%', ' ':
		v.state = vtEscSkip
	case '7':
		v.saveCursor()
	case '8':
		v.restoreCursor()
	case 'D':
		v.index()
	case 'E':
		v.x = 0
		v.index()
	case 'M':
		v.wrapNext = false
		if v.y == v.top {
			v.scroll(v.top, -1)
		} else {
			v.y = max(0, v.y-1)
		}
	case 'c':
		v.reset()
	}
}

func (v *vtScreen) screenIndex() int {
	if v.onAlt {
		return 1
	}
	return 0
}

func (v *vtScreen) saveCursor() { v.saved[v.screenIndex()] = vtCursor{v.x, v.y} }

func (v *vtScreen) restoreCursor() {
	c := v.saved[v.screenIndex()]
	v.moveTo(c.x, c.y)
}

func (v *vtScreen) moveTo(x, y int) {
	v.x, v.y, v.wrapNext = min(max(x, 0), v.cols-1), min(max(y, 0), v.rows-1), false
}

// index moves down a line, scrolling at the bottom of the scroll region.
func (v *vtScreen) index() {
	v.wrapNext = false
	if v.y == v.bot {
		v.scroll(v.top, 1)
	} else {
		v.y = min(v.rows-1, v.y+1)
	}
}

// scroll moves the lines from line `from` to the end of the scroll region up by n (down when negative).
func (v *vtScreen) scroll(from, n int) {
	if from > v.bot {
		return
	}
	area := v.grid()[from : v.bot+1]
	n = min(max(n, -len(area)), len(area))
	switch {
	case n > 0:
		copy(area, area[n:])
		for i := len(area) - n; i < len(area); i++ {
			area[i] = make([]rune, v.cols)
		}
	case n < 0:
		copy(area[-n:], area)
		for i := 0; i < -n; i++ {
			area[i] = make([]rune, v.cols)
		}
	}
}

func runeCells(r rune) int {
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
		return 0
	}
	if r >= 0x1100 {
		if k := width.LookupRune(r).Kind(); k == width.EastAsianWide || k == width.EastAsianFullwidth {
			return 2
		}
	}
	return 1
}

func (v *vtScreen) print(r rune) {
	if v.g[v.shift] && r >= '`' && r <= '~' {
		switch r {
		case 'x':
			r = '│'
		case 'q':
			r = '─'
		default:
			r = '┼'
		}
	}
	w := runeCells(r)
	if w == 0 {
		return
	}
	if v.wrapNext || v.x+w > v.cols {
		v.x = 0
		v.index()
	}
	row := v.grid()[v.y]
	v.breakWide(row, v.x)
	v.breakWide(row, v.x+w)
	row[v.x] = r
	if w == 2 {
		row[v.x+1] = wideTail
	}
	v.last = r
	if v.x += w; v.x >= v.cols {
		v.x, v.wrapNext = v.cols-1, true
	}
}

// breakWide clears a wide character that column x cuts in two.
func (v *vtScreen) breakWide(row []rune, x int) {
	if x > 0 && x < len(row) && row[x] == wideTail {
		row[x-1], row[x] = 0, 0
	}
}

func (v *vtScreen) erase(row []rune, from, to int) {
	from, to = min(max(from, 0), len(row)), min(max(to, 0), len(row))
	if from >= to {
		return
	}
	v.breakWide(row, from)
	v.breakWide(row, to)
	clear(row[from:to])
}

func (v *vtScreen) csi(params string, final byte) {
	if strings.HasPrefix(params, "?") {
		if final == 'h' || final == 'l' {
			for _, p := range strings.Split(params[1:], ";") {
				v.mode(p, final == 'h')
			}
		}
		return
	}
	if strings.ContainsAny(params, "<=>?!\"#$%&'()*+,-./ ") {
		return // other private and intermediate forms change nothing shown here
	}
	args := strings.Split(params, ";")
	arg := func(i, or int) int {
		if i < len(args) {
			if n, err := strconv.Atoi(args[i]); err == nil && n > 0 {
				return min(n, maxVTSize)
			}
		}
		return or
	}
	n := arg(0, 1)
	g := v.grid()
	row := g[v.y]
	switch final {
	case 'A':
		v.moveTo(v.x, v.y-n)
	case 'B', 'e':
		v.moveTo(v.x, v.y+n)
	case 'C', 'a':
		v.moveTo(v.x+n, v.y)
	case 'D':
		v.moveTo(v.x-n, v.y)
	case 'E':
		v.moveTo(0, v.y+n)
	case 'F':
		v.moveTo(0, v.y-n)
	case 'G', '`':
		v.moveTo(n-1, v.y)
	case 'd':
		v.moveTo(v.x, n-1)
	case 'H', 'f':
		v.moveTo(arg(1, 1)-1, n-1)
	case 'J':
		switch arg(0, 0) {
		case 0:
			v.erase(row, v.x, v.cols)
			for i := v.y + 1; i < v.rows; i++ {
				clear(g[i])
			}
		case 1:
			v.erase(row, 0, v.x+1)
			for i := 0; i < v.y; i++ {
				clear(g[i])
			}
		case 2:
			for i := range g {
				clear(g[i])
			}
		}
	case 'K':
		switch arg(0, 0) {
		case 0:
			v.erase(row, v.x, v.cols)
		case 1:
			v.erase(row, 0, v.x+1)
		case 2:
			clear(row)
		}
	case 'X':
		v.erase(row, v.x, v.x+n)
	case 'P':
		n = min(n, v.cols-v.x)
		v.breakWide(row, v.x)
		v.breakWide(row, v.x+n)
		copy(row[v.x:], row[v.x+n:])
		clear(row[v.cols-n:])
	case '@':
		n = min(n, v.cols-v.x)
		v.breakWide(row, v.x)
		copy(row[v.x+n:], row[v.x:])
		clear(row[v.x : v.x+n])
		if row[v.cols-1] != 0 && row[v.cols-1] != wideTail && runeCells(row[v.cols-1]) == 2 {
			row[v.cols-1] = 0
		}
	case 'L':
		if v.y >= v.top && v.y <= v.bot {
			v.scroll(v.y, -n)
		}
	case 'M':
		if v.y >= v.top && v.y <= v.bot {
			v.scroll(v.y, n)
		}
	case 'S':
		v.scroll(v.top, n)
	case 'T':
		v.scroll(v.top, -n)
	case 'b':
		for i := 0; i < n && v.last != 0; i++ {
			v.print(v.last)
		}
	case 'r':
		top, bot := n-1, min(arg(1, v.rows), v.rows)-1
		if top < bot {
			v.top, v.bot = top, bot
			v.moveTo(0, 0)
		}
	case 's':
		v.saveCursor()
	case 'u':
		v.restoreCursor()
	}
}

func (v *vtScreen) mode(p string, on bool) {
	switch p {
	case "2004":
		v.bracketedPaste = on
	case "47", "1047", "1049":
		if on == v.onAlt {
			return
		}
		if on {
			v.saveCursor()
			v.alt = blankRows(v.cols, v.rows)
		}
		v.onAlt, v.wrapNext = on, false
		v.top, v.bot = 0, v.rows-1
		if !on {
			v.restoreCursor()
		}
	}
}

func (v *vtScreen) finishOSC() {
	v.state = vtGround
	if v.long {
		return
	}
	code, body, _ := strings.Cut(string(v.seq), ";")
	switch code {
	case "0", "2":
		if body = strings.ToValidUTF8(body, ""); body != v.title {
			v.title, v.titleAt = body, v.now()
		}
	case "9":
		if p, ok := strings.CutPrefix(body, "4;"); ok {
			v.busy = strings.HasPrefix(p, "1") || strings.HasPrefix(p, "3")
		}
	case "133":
		if strings.HasPrefix(body, "A") { // the shell shows its prompt again
			v.busy = false
			v.programs.backAtPrompt()
		}
	case "7501":
		if strings.TrimSpace(body) == "?" {
			v.probed = true
			return
		}
		fg := 0
		if v.foreground != nil {
			fg = v.foreground()
		}
		v.said.note(v.programs.report(body, fg, v.now()), fg)
	}
}
