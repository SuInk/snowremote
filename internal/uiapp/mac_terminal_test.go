package uiapp

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// The terminals are tabs: + opens one, a click shows another, × ends one and shows its neighbour, and
// one with something running in it asks first.
func TestTerminalTabs(t *testing.T) {
	a, tt, _ := appHome(t)
	a.connectToEndpoint(a.discovered[0].Endpoint)
	if !pump(t, tt, 8*time.Second, func() bool { return a.conn != nil }) {
		t.Fatal("not connected")
	}
	a.selectConnected()
	a.page = navTerminals
	count := func(n int) {
		t.Helper()
		if !pump(t, tt, 8*time.Second, func() bool { return len(a.snapshot.Sessions) == n && a.activeTermID != "" && a.termAwait == nil }) {
			t.Fatalf("%d terminals, want %d; open %q", len(a.snapshot.Sessions), n, a.activeTermID)
		}
	}
	count(1)
	first := a.activeTermID
	for n := 2; n <= 3; n++ {
		a.createAndOpenTerm("shell", "终端")
		count(n)
	}
	last := a.activeTermID
	if last == first {
		t.Fatal("the new one doesn't open")
	}
	if !pump(t, tt, 8*time.Second, func() bool { return a.stats.now.MemTotal > 0 && tt.HasText("CPU ") && tt.HasText("内存 ") }) {
		t.Errorf("the line under it: %v", tt.Texts())
	}
	for _, s := range a.snapshot.Sessions {
		defer a.killTerm(s.SessionID)
	}

	// It takes the keys as it opens, without a click.
	pump(t, tt, 20*time.Second, func() bool { return strings.TrimSpace(a.termWidget.Text()) != "" }) // its prompt
	tt.Type("echo 键盘$((40+2))")
	tt.Key(0, ui.KeyEnter)
	if !pump(t, tt, 8*time.Second, func() bool { return strings.Contains(a.termWidget.Text(), "\n键盘42") }) {
		t.Errorf("typing doesn't reach it: %q", a.termWidget.Text())
	}

	// How it looks with work in it.
	atWork := func() { // the computer's next word on them undoes it
		ses := a.snapshot.Sessions
		ses[0].Cwd, ses[1].Title, ses[1].Cwd, ses[1].AIStatus = "/Users/plan/project/anyremote", "Claude Code", "/Users/plan/project/site", protocol.AIApproval
		tt.Frame()
	}
	_ = a.termConn.Resize(100, 30)
	_, _ = a.termConn.Write([]byte("clear; printf '\\033[34m~/project/anyremote\\033[0m \\033[35mmain\\033[0m\\n\\033[32mok\\033[0m   internal/host   \\033[90m9.04s\\033[0m\\n\\033[33m M\\033[0m CHANGELOG.md\\n\\033[31mFAIL\\033[0m internal/uiapp\\n'\n"))
	pump(t, tt, 1200*time.Millisecond, func() bool { return false })
	atWork()
	saveSnap(t, tt, "term_tabs.png")
	tt.SetSize(760, 600)
	tt.Advance(300 * time.Millisecond)
	saveSnap(t, tt, "term_tabs_narrow.png")
	tt.SetSize(1300, 860)
	atWork()

	if err := tt.Click("anyremote"); err != nil {
		t.Fatalf("%v: %v", err, tt.Texts())
	}
	if tt.Frame(); a.activeTermID != first {
		t.Errorf("a click shows %q, not %q", a.activeTermID, first)
	}

	at := func(id string) (s protocol.TermSessionInfo) {
		for _, s := range a.snapshot.Sessions {
			if s.SessionID == id {
				return s
			}
		}
		t.Fatalf("no terminal %q", id)
		return
	}
	busy := at(first)
	busy.AtPrompt = false
	a.askKillTerm(busy)
	tt.Frame()
	if !tt.HasText("该终端内正在运行的进程将一并终止。") || len(a.snapshot.Sessions) != 3 {
		t.Fatalf("ends without asking: %v", tt.Texts())
	}
	saveSnap(t, tt, "term_end.png")
	clickOn(t, tt, "取消")
	if a.termEnd.open || len(a.snapshot.Sessions) != 3 {
		t.Error("取消 ends it")
	}
	idle := at(first)
	idle.AtPrompt = true
	a.askKillTerm(idle)
	if a.termEnd.open || len(a.snapshot.Sessions) != 2 || a.activeTermID != a.snapshot.Sessions[0].SessionID {
		t.Errorf("idle: asks %v, %d left, %q open", a.termEnd.open, len(a.snapshot.Sessions), a.activeTermID)
	}
	for len(a.snapshot.Sessions) > 0 {
		a.killTerm(a.snapshot.Sessions[0].SessionID)
	}
	if !pump(t, tt, 5*time.Second, func() bool { return tt.HasText("没有打开的终端") }) {
		t.Errorf("the last one gone: %v", tt.Texts())
	}
	pump(t, tt, 1500*time.Millisecond, func() bool { return false })
	if len(a.snapshot.Sessions) != 0 || a.activeTermID != "" {
		t.Errorf("one comes back: %+v", a.snapshot.Sessions)
	}
}

// Many terminals share the room, and stay in it.
func TestManyTerminalTabs(t *testing.T) {
	a, tt, _ := appHome(t)
	a.connectToEndpoint(a.discovered[0].Endpoint)
	pump(t, tt, 8*time.Second, func() bool { return a.conn != nil })
	a.selectConnected()
	a.page = navTerminals
	pump(t, tt, 8*time.Second, func() bool { return a.activeTermID != "" && len(a.snapshot.Sessions) == 1 })
	id := a.activeTermID
	defer a.killTerm(id)
	for _, n := range []int{6, 14, 30} {
		list := a.snapshot.Sessions[:1:1]
		for i := 1; i < n; i++ {
			list = append(list, protocol.TermSessionInfo{SessionID: fmt.Sprint("x", i), Title: "终端", Cwd: fmt.Sprintf("/Users/plan/project/long-name-%d", i), Running: true, AtPrompt: true})
		}
		a.snapshot.Sessions = list
		tt.Frame()
		saveSnap(t, tt, fmt.Sprintf("term_tabs_%d.png", n))
		const w = 1300
		if in, ok := tt.Access("新建终端"); !ok || in.Bounds.X+in.Bounds.W > w {
			t.Errorf("%d: + is at %+v of %v", n, in.Bounds, w)
		}
	}
}

func TestTermTabName(t *testing.T) {
	for _, tc := range []struct {
		s    protocol.TermSessionInfo
		want string
	}{
		{protocol.TermSessionInfo{Title: "终端", Cwd: "/Users/plan/project/anyremote"}, "anyremote"},
		{protocol.TermSessionInfo{Title: "终端", Cwd: "/Users/plan"}, "终端"},
		{protocol.TermSessionInfo{Title: "终端", Cwd: `C:\Users\plan\work`}, "work"},
		{protocol.TermSessionInfo{Title: "终端", Cwd: "/"}, "终端"},
		{protocol.TermSessionInfo{Title: "终端"}, "终端"},
		{protocol.TermSessionInfo{Title: "编译", Cwd: "/Users/plan/project"}, "编译"},
		{protocol.TermSessionInfo{Title: "Claude Code", PresetID: "claude", Cwd: "/Users/plan/x"}, "Claude Code"},
	} {
		if got := termTabName(tc.s); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.s, got, tc.want)
		}
	}
}

// The colors of a terminal read on its card, in both themes; black and white may be either's own.
func TestTermColorsRead(t *testing.T) {
	for _, dark := range []bool{true, false} {
		th := termTheme(dark)
		for i, col := range th.Palette {
			if i%8 == 0 || i%8 == 7 {
				continue
			}
			if r := contrast(col, th.Background); r < 4.5 {
				t.Errorf("dark %v: color %d is %.1f:1", dark, i, r)
			}
		}
		if r := contrast(th.Foreground, th.Background); r < 9 {
			t.Errorf("dark %v: text is %.1f:1", dark, r)
		}
	}
}

// contrast is WCAG's ratio of two opaque colors.
func contrast(a, b ui.Color) float64 {
	lum := func(c ui.Color) float64 {
		one := func(v uint8) float64 {
			f := float64(v) / 255
			if f <= 0.04045 {
				return f / 12.92
			}
			return math.Pow((f+0.055)/1.055, 2.4)
		}
		return 0.2126*one(c.R) + 0.7152*one(c.G) + 0.0722*one(c.B)
	}
	x, y := lum(a)+0.05, lum(b)+0.05
	return max(x, y) / min(x, y)
}
