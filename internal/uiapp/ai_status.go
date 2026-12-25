package uiapp

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// What AI apps and agents on the computer are doing, as the phone shows it: working, waiting for
// a yes/no, finished while you weren't looking (待回复, until you open it), or idle.

type aiShown int

const (
	aiNone aiShown = iota
	aiWorking
	aiApproval
	aiWaiting
	aiIdle
)

func (s aiShown) text() string {
	switch s {
	case aiWorking:
		return tr("工作中")
	case aiApproval:
		return tr("待确认")
	case aiWaiting:
		return tr("待回复")
	case aiIdle:
		return tr("空闲")
	}
	return ""
}

func (s aiShown) color(t *ui.Theme) ui.Color {
	switch s {
	case aiWorking:
		return ui.Hex("#0A84FF")
	case aiApproval:
		return ui.Hex("#FF9500")
	case aiWaiting:
		return t.Success
	}
	return t.TextMuted
}

// sideText is the status in the sidebar's 进行中.
func (s aiShown) sideText() string {
	switch s {
	case aiApproval:
		return tr("等你确认")
	case aiWaiting:
		return tr("等你回复")
	}
	return s.text()
}

func (s aiShown) sideColor(t *ui.Theme) ui.Color {
	if s.needsYou() {
		return aiApproval.color(t)
	}
	return s.color(t)
}

// termDoing is a running terminal without an AI at work in it: a command runs, or nothing does.
func termDoing(s protocol.TermSessionInfo) string {
	if s.AtPrompt || s.AIStatus == protocol.AIIdle {
		return tr("空闲")
	}
	return tr("运行中")
}

func (s aiShown) needsYou() bool { return s == aiApproval || s == aiWaiting }

func windowKey(id uint32) string { return fmt.Sprintf("w:%d", id) }
func termKey(id string) string   { return "t:" + id }

// noteAIStatus remembers what was working and has now finished while not open here.
func (a *App) noteAIStatus(s protocol.StateSnapshot) {
	if a.aiUnseen == nil || a.aiHost != s.Host.HostID { // another computer has the same window numbers
		a.aiUnseen, a.aiLast, a.aiHost = map[string]bool{}, nil, s.Host.HostID
	}
	now := map[string]protocol.AIStatus{}
	for _, app := range s.Apps {
		for _, w := range app.Windows {
			if w.AIStatus != "" {
				now[windowKey(w.WindowID)] = w.AIStatus
			}
		}
	}
	for _, t := range s.Sessions {
		if t.AIStatus != "" {
			now[termKey(t.SessionID)] = t.AIStatus
		}
	}
	open := ""
	if a.mode == modeWindowStream {
		if a.activeWindow != nil {
			open = windowKey(a.activeWindow.WindowID)
		}
	} else if a.termOnScreen() {
		open = termKey(a.activeTermID)
	}
	fresh := false
	for key, st := range now {
		switch {
		case st == protocol.AIWorking || st == protocol.AIApproval:
			delete(a.aiUnseen, key)
		case (a.aiLast[key] == protocol.AIWorking || a.aiLast[key] == protocol.AIApproval) && key != open:
			a.aiUnseen[key], fresh = true, true
		}
	}
	if fresh && a.desktop {
		a.clearViewerSeen(readViewerSeen(a.viewerSeenDir())) // open in a window of its own
	}
	for key := range a.aiUnseen {
		if _, ok := now[key]; !ok {
			delete(a.aiUnseen, key)
		}
	}
	a.aiLast = now
}

func (a *App) shown(key string, st protocol.AIStatus) aiShown {
	switch st {
	case protocol.AIWorking:
		return aiWorking
	case protocol.AIApproval:
		return aiApproval
	case protocol.AIIdle:
		if a.aiUnseen[key] {
			return aiWaiting
		}
		return aiIdle
	}
	return aiNone
}

// termOnScreen: 终端 shows the open terminal, not the records of a computer that is away.
func (a *App) termOnScreen() bool {
	if a.mode == modeWindowStream || a.page != navTerminals || a.activeTermID == "" {
		return false
	}
	_, away := a.awayDevice()
	return !away
}

func (a *App) windowShown(w protocol.WindowInfo) aiShown {
	return a.shown(windowKey(w.WindowID), w.AIStatus)
}
func (a *App) termShown(t protocol.TermSessionInfo) aiShown {
	if t.SessionID == a.activeTermID && a.termOnScreen() {
		delete(a.aiUnseen, termKey(t.SessionID)) // back on its page
	}
	return a.shown(termKey(t.SessionID), t.AIStatus)
}

// needingYou counts windows and terminals waiting for a yes/no or a look.
func (a *App) needingYou() int { return a.windowsNeedingYou() + a.termsNeedingYou() }

func (a *App) windowsNeedingYou() int {
	n := 0
	for _, app := range a.snapshot.Apps {
		for _, w := range app.Windows {
			if a.windowShown(w).needsYou() {
				n++
			}
		}
	}
	return n
}

func (a *App) termsNeedingYou() int {
	n := 0
	for _, t := range a.snapshot.Sessions {
		if a.termShown(t).needsYou() {
			n++
		}
	}
	return n
}

// aiBadge is the status, always the same size so a change never moves the row.
func aiBadge(c *ui.Context, s aiShown) {
	if s == aiNone {
		return
	}
	t := c.Theme()
	col := s.color(t)
	ui.Row(c).Width(54).Height(20).Shrink(0).Radius(10).Gap(4).Center().Background(col.Alpha(0.13)).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(col)
		ui.Text(c, s.text()).FontSize(11).Bold().TextColor(col)
	})
}
