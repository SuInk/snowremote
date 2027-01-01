package uiapp

import (
	"fmt"
	"reflect"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// SavedTerminal is a terminal that ran on a computer when it was last connected. 终端 lists them while
// the computer isn't connected, so going back to one is a single click. The phones keep the same
// (SavedTerminals.swift, SavedTerminals.kt).
type SavedTerminal struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// savedTerminalsMax is how many are kept of a computer, the newest ones.
const savedTerminalsMax = 8

// savedTerminals is what to keep of a computer's sessions: the running ones, names told apart by number.
func savedTerminals(sessions []protocol.TermSessionInfo) []SavedTerminal {
	var list []SavedTerminal
	count := map[string]int{}
	for _, s := range sessions {
		if s.Running && s.SessionID != "" {
			name := firstNonEmpty(s.Title, s.Command, tr("终端"))
			count[name]++
			list = append(list, SavedTerminal{s.SessionID, name})
		}
	}
	at := map[string]int{}
	for i, t := range list {
		if count[t.Name] > 1 {
			at[t.Name]++
			list[i].Name = fmt.Sprintf("%s %d", t.Name, at[t.Name])
		}
	}
	return list[max(0, len(list)-savedTerminalsMax):]
}

// rememberTerminals keeps the connected computer's terminals.
func (a *App) rememberTerminals(s protocol.StateSnapshot) {
	id := s.Host.HostID
	now, was := savedTerminals(s.Sessions), a.settings.LastTerminals[id]
	if id == "" || len(now) == 0 && len(was) == 0 || reflect.DeepEqual(now, was) {
		return
	}
	if a.settings.LastTerminals == nil {
		a.settings.LastTerminals = map[string][]SavedTerminal{}
	}
	if len(now) == 0 {
		delete(a.settings.LastTerminals, id)
	} else {
		a.settings.LastTerminals[id] = now
	}
	// A program may change its terminal's title every second: that alone is written now and then.
	same := len(now) == len(was)
	for i := 0; same && i < len(now); i++ {
		same = now[i].ID == was[i].ID
	}
	if !same || time.Since(a.termsSavedAt) > time.Minute {
		a.termsSavedAt = time.Now()
		a.saveSettings()
	}
}

// wantedTerm is a saved terminal clicked, to open once its computer is connected.
type wantedTerm struct {
	host string
	SavedTerminal
}

// openSavedTerm connects to the computer and opens the terminal there.
func (a *App) openSavedTerm(sc sideComputer, t SavedTerminal) {
	a.connectComputer(sc) // forgets one wanted before
	a.wantTerm = &wantedTerm{sc.id, t}
}

// openWantedTerm opens it, now that a computer is connected; one that ended since is said to have.
func (a *App) openWantedTerm(s protocol.StateSnapshot) {
	w := a.wantTerm
	a.wantTerm = nil
	if w == nil || w.host != s.Host.HostID || a.page != navTerminals {
		return
	}
	for _, t := range s.Sessions {
		if t.SessionID == w.ID && t.Running {
			a.attachRemoteTerm(t.SessionID, firstNonEmpty(t.Title, t.Command, tr("终端")))
			return
		}
	}
	a.errorBanner = fmt.Sprintf(tr("终端「%s」已结束，请新建终端会话。"), w.Name)
}

// renderSavedTermRow is one of a computer's terminals from last time.
func (a *App) renderSavedTermRow(c *ui.Context, sc sideComputer, s SavedTerminal) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("ph-term-last-"+sc.id+s.ID)).FillWidth().MinHeight(54).Padding(9, 16).Gap(14).
		AlignItems(ui.Center).Label(s.Name).FocusRing(false)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	opening := a.connecting && a.wantTerm != nil && a.wantTerm.host == sc.id && a.wantTerm.ID == s.ID
	b.Children(func() {
		ui.Box(c).Size(34, 24).Shrink(0).Center().Children(func() {
			sf(c, "apple.terminal", svgTerminal, 20).Color(macAccent(t))
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, s.Name).FontSize(15.5).SingleLine()
			sub := tr("上次打开")
			if opening {
				sub = tr("正在打开…")
			}
			ui.Text(c, sub).FontSize(13).TextColor(t.TextMuted).SingleLine()
		})
		sf(c, "chevron.right", svgChevronRight, 12).Color(t.TextMuted)
	})
	if b.Clicked() && !opening {
		a.openSavedTerm(sc, s)
	}
}
