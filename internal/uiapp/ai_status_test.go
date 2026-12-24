package uiapp

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

// 等你回复 is what finished while it wasn't open here, until it is opened.
func TestFinishedWhileNotOpen(t *testing.T) {
	a := &App{page: navTerminals, mode: modeBrowser}
	say := func(host string, term, win protocol.AIStatus) (aiShown, aiShown) {
		s := protocol.StateSnapshot{
			Host:     protocol.HostInfo{HostID: host},
			Apps:     []protocol.AppEntry{{Windows: []protocol.WindowInfo{{WindowID: 5, AIStatus: win}}}},
			Sessions: []protocol.TermSessionInfo{{SessionID: "t1", Running: true, AIStatus: term}},
		}
		a.noteAIStatus(s)
		a.snapshot = s
		return a.termShown(s.Sessions[0]), a.windowShown(s.Apps[0].Windows[0])
	}
	check := func(what string, term, win, wantTerm, wantWin aiShown) {
		t.Helper()
		if term != wantTerm || win != wantWin {
			t.Fatalf("%s: terminal %q, window %q; want %q, %q", what, term.text(), win.text(), wantTerm.text(), wantWin.text())
		}
	}
	const w, ok, idle = protocol.AIWorking, protocol.AIApproval, protocol.AIIdle

	tt, wt := say("a", w, w)
	check("working", tt, wt, aiWorking, aiWorking)
	tt, wt = say("a", idle, idle)
	check("neither is open", tt, wt, aiWaiting, aiWaiting)

	// The terminal is open, then stays attached behind another page.
	a.activeTermID = "t1"
	say("a", w, w)
	tt, _ = say("a", idle, w)
	check("open", tt, aiWorking, aiIdle, aiWorking)
	a.page = navDevices
	say("a", w, w)
	tt, _ = say("a", idle, w)
	check("behind another page", tt, aiWorking, aiWaiting, aiWorking)
	a.page = navTerminals
	if got := a.termShown(a.snapshot.Sessions[0]); got != aiIdle {
		t.Fatalf("back on its page: %q", got.text())
	}

	// Answered at the computer, and done before the next look.
	a.activeTermID = ""
	tt, _ = say("a", ok, w)
	check("asks", tt, aiWorking, aiApproval, aiWorking)
	tt, _ = say("a", idle, w)
	check("answered elsewhere", tt, aiWorking, aiWaiting, aiWorking)

	// Another computer's window 5 has nothing to do with this one's.
	tt, wt = say("b", idle, idle)
	check("another computer", tt, wt, aiIdle, aiIdle)
}

func TestTermDoing(t *testing.T) {
	for _, c := range []struct {
		s    protocol.TermSessionInfo
		want string
	}{
		{protocol.TermSessionInfo{AtPrompt: true}, "空闲"},
		{protocol.TermSessionInfo{AIStatus: protocol.AIIdle}, "空闲"},
		{protocol.TermSessionInfo{}, "运行中"},
	} {
		if got := termDoing(c.s); got != c.want {
			t.Errorf("%+v: %q, want %q", c.s, got, c.want)
		}
	}
}

// 进行中 says what each terminal is doing.
func TestSidebarInProgress(t *testing.T) {
	a := newTestApp(t)
	a.conn = &clientconn.Client{}
	defer func() { a.conn = nil }()
	a.page, a.mode = navDevices, modeBrowser
	terms := func(st protocol.AIStatus) protocol.StateSnapshot {
		return protocol.StateSnapshot{Sessions: []protocol.TermSessionInfo{
			{SessionID: "1", Title: "修登录页的 bug", Running: true, AIStatus: st},
			{SessionID: "2", Title: "改文案", Running: true, AIStatus: protocol.AIApproval},
			{SessionID: "3", Title: "重构", Running: true, AIStatus: protocol.AIWorking},
			{SessionID: "4", Title: "make check", Running: true},
			{SessionID: "5", Title: "zsh", Running: true, AtPrompt: true},
		}}
	}
	a.noteAIStatus(terms(protocol.AIWorking))
	a.snapshot = terms(protocol.AIIdle)
	a.noteAIStatus(a.snapshot)
	tt := ui.NewTesterWith(func(c *ui.Context) { a.renderSidebarInProgress(c, "") }, 280, 220, ui.TesterOptions{})
	tt.SetScale(2)
	tt.Frame()
	for _, want := range []string{"等你回复", "等你确认", "工作中", "运行中", "空闲"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %v", want, tt.Texts())
		}
	}
	snap(t, tt, "sidebar_in_progress.png")
}
