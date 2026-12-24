package uiapp

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - 终端 (desktop)
//
// The connected computer's terminals as a column beside the open one, whose title, folder and size are
// over its dark rounded card, with 结束. Terminals run on the computer, so they outlive this Mac's
// connection.

const termListWidth = 216

// termCardBg is the dark card the terminal's screen sits on, and the screen's own background.
var termCardBg = ui.Hex("#0C0C0D")

// renderMacTerminals is the desktop 终端 page while a computer is connected.
func (a *App) renderMacTerminals(c *ui.Context) {
	t := c.Theme()
	a.ensureDefaultTerminal()
	c.OnShortcut(ui.Cmd, ui.KeyT, func() { a.createAndOpenTerm("shell", tr("终端")) })
	q := queryOf(a.termQuery)
	var running, ended []protocol.TermSessionInfo
	for _, s := range a.snapshot.Sessions {
		switch {
		case !nameMatches(s.Title+" "+s.Command+" "+s.Cwd, q):
		case s.Running:
			running = append(running, s)
		default:
			ended = append(ended, s)
		}
	}
	switch a.pageSort("terms", termSorts()) {
	case "name":
		byText(running, func(s protocol.TermSessionInfo) string { return firstNonEmpty(s.Title, s.Command) })
	case "waiting":
		slices.SortStableFunc(running, func(x, y protocol.TermSessionInfo) int {
			rank := func(s protocol.TermSessionInfo) int {
				if a.termShown(s).needsYou() {
					return 0
				}
				return 1
			}
			return rank(x) - rank(y)
		})
	}
	renderTermColumns(c, func() {
		for _, s := range running {
			a.renderTermRow(c, s)
		}
		if len(ended) > 0 {
			ui.Text(c, tr("已结束")).FontSize(12).FontWeight(600).TextColor(t.TextMuted).Padding(12, 8, 4, 8).SingleLine()
			for _, s := range ended {
				a.renderTermRow(c, s)
			}
		}
		if len(running)+len(ended) == 0 {
			msg := tr("还没有终端。")
			if q != "" {
				msg = tr("没有符合的终端")
			}
			ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted).Padding(8, 8)
		}
	}, func() {
		cur, ok := a.activeTermSession()
		sub := shortHomePath(cur.Cwd)
		if cur.Cols > 0 && cur.Rows > 0 {
			if sub != "" {
				sub += " · "
			}
			sub += fmt.Sprintf("%d × %d", cur.Cols, cur.Rows)
		}
		termHeader(c, cur.Title, sub, func() {
			if ok && a.conn != nil && barButton(c, "term-kill", "", nil, tr("结束"), "danger").Tooltip(tr("结束终端")).Clicked() {
				a.killTerm(cur.SessionID)
			}
		})
		ui.Box(c).Grow(1).Basis(0).FillWidth().Radius(12).Clip().Background(termCardBg).Children(func() {
			switch {
			case a.termWidget != nil:
				ui.Box(c).Fill().Padding(12, 14).Children(func() {
					terminal.View(c, a.termWidget).Fill()
				})
			case len(a.snapshot.Sessions) == 0 && a.conn != nil:
				ui.Column(c).Fill().Center().Gap(10).Children(func() {
					ui.Text(c, tr("没有打开的终端")).FontSize(13).TextColor(ui.RGBA(235, 235, 245, 0.6))
					if macButton(c.Key("term-empty-new"), tr("新建终端"), true).Clicked() {
						a.createAndOpenTerm("shell", tr("终端"))
					}
				})
			default:
				ui.Column(c).Fill().Center().Children(func() { ui.Spinner(c) })
			}
		})
	})
}

// renderTermColumns is the page's two columns: the terminals, and the one shown.
func renderTermColumns(c *ui.Context, list, shown func()) {
	t := c.Theme()
	ui.Row(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Scroll(c).Width(termListWidth).Shrink(0).FillHeight().Children(func() {
			ui.Column(c).FillWidth().Padding(12, 10).Gap(2).Children(list)
		})
		ui.Box(c).Width(0.5).FillHeight().Shrink(0).Background(t.Text.Alpha(0.1))
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Padding(12, 14, 14, 14).Gap(10).Children(shown)
	})
}

// termHeader is what is over the terminal shown.
func termHeader(c *ui.Context, title, sub string, actions func()) {
	ui.Row(c).FillWidth().MinHeight(34).Padding(0, 2).Gap(10).Shrink(0).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, title).FontSize(13.5).FontWeight(600).SingleLine()
			if sub != "" {
				ui.Text(c, sub).FontSize(12).TextColor(c.Theme().TextMuted).FontFeatures("tnum").SingleLine()
			}
		})
		actions()
	})
}

// termListRow is a terminal in the list: icon (nil for a terminal's own), two lines, something at its end.
func termListRow(c *ui.Context, key, title, sub string, selected bool, icon, end func()) ui.Element {
	t := c.Theme()
	row := ui.ButtonBase(c.Key(key)).FillWidth().MinHeight(44).Padding(5, 8).Radius(9).Gap(9).AlignItems(ui.Center).
		Label(title).Selected(selected).FocusRing(false)
	deviceRowFill(c, row, selected)
	row.Children(func() {
		if icon != nil {
			icon()
		} else {
			ui.Box(c).Size(26, 26).Radius(7).Shrink(0).Center().Background(t.Text.Alpha(0.09)).Children(func() {
				sf(c, "apple.terminal", svgTerminal, 13).Color(t.Text.Alpha(0.75))
			})
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(500).SingleLine()
			ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		})
		if end != nil {
			end()
		}
	})
	return row
}

// renderSideShowButton is room for the traffic lights and the button that brings the sidebar back.
func (a *App) renderSideShowButton(c *ui.Context) {
	ui.Box(c).Width(56).Shrink(0)
	if sideToggleButton(c, "side-show", tr("展开侧栏")).Clicked() {
		a.sideHidden = false
	}
}

// renderHiddenSideControls is what stands for the sidebar while it is hidden: room for the traffic
// lights, the button that brings it back, and the computer capsule.
func (a *App) renderHiddenSideControls(c *ui.Context) {
	t := c.Theme()
	a.renderSideShowButton(c)
	a.computerCapsule(c)
	ui.Box(c).Width(0.5).Height(18).Shrink(0).Background(t.Text.Alpha(0.12))
}

// activeTermSession is the session of the open terminal.
func (a *App) activeTermSession() (protocol.TermSessionInfo, bool) {
	for _, s := range a.snapshot.Sessions {
		if s.SessionID == a.activeTermID {
			return s, true
		}
	}
	return protocol.TermSessionInfo{}, false
}

func (a *App) killTerm(id string) {
	if a.conn == nil {
		return
	}
	if id == a.activeTermID {
		a.closeActiveTermWidget()
	}
	_ = a.conn.KillTerm(id)
	a.forgetTermText(a.snapshot.Host.HostID, id)
}

// termApp is the AI app a terminal runs, by its preset, if any.
func (a *App) termApp(s protocol.TermSessionInfo) (protocol.AppEntry, bool) {
	if s.PresetID == "" || s.PresetID == "shell" {
		return protocol.AppEntry{}, false
	}
	for _, app := range a.snapshot.Apps {
		if app.ID == s.PresetID {
			return app, true
		}
	}
	return protocol.AppEntry{}, false
}

// renderTermRow is one session in the column: its app's icon, title, whether it runs and on how many
// devices, and what an AI in it is doing.
func (a *App) renderTermRow(c *ui.Context, s protocol.TermSessionInfo) {
	sub := firstNonEmpty(shortHomePath(s.Cwd), termDoing(s))
	switch {
	case !s.Running:
		sub = tr("已结束")
	case s.Clients > 1:
		sub = fmt.Sprintf(tr("%d 台设备在用"), s.Clients)
	}
	var icon func()
	if app, ok := a.termApp(s); ok {
		icon = func() {
			ui.Box(c).Size(26, 26).Radius(7).Clip().Shrink(0).Center().Children(func() { a.renderAppIcon(c, app, 26) })
		}
	}
	row := termListRow(c, "tsess-"+s.SessionID, s.Title, sub, s.SessionID == a.activeTermID, icon, func() {
		if st := a.termShown(s); st != aiNone && st != aiIdle {
			aiBadge(c, st)
		}
	})
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(tr("打开")).Chosen() {
			a.attachRemoteTerm(s.SessionID, s.Title)
		}
		if m.Item(tr("拷贝目录")).Disabled(s.Cwd == "").Chosen() {
			c.WriteClipboard(s.Cwd)
		}
		m.Separator()
		if m.Item(tr("结束终端")).Danger().Chosen() {
			a.killTerm(s.SessionID)
		}
	})
	if row.Clicked() && s.SessionID != a.activeTermID {
		a.attachRemoteTerm(s.SessionID, s.Title)
	}
}

// renderNewTermButton is + with its menu: a shell, then the AI that runs in a terminal, the ones the
// computer doesn't have grayed out.
func (a *App) renderNewTermButton(c *ui.Context) {
	b := barIcon(c, "term-new", "plus", svgPlus, tr("新建终端"), false).Tooltip(tr("新建终端") + " " + keyLabel("T"))
	b.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item(tr("终端（Shell）")).Shortcut(ui.Cmd, ui.KeyT).Chosen() {
			a.createAndOpenTerm("shell", tr("终端"))
		}
		// The AI CLIs the computer has, and those of AI apps it has without their CLI, grayed.
		var ai []protocol.AppEntry
		for _, app := range a.snapshot.Apps {
			if app.Category == protocol.CategoryTerminal {
				continue
			}
			if app.InstalledCLI || (app.Category == protocol.CategoryAICoding && app.InstalledGUI) {
				ai = append(ai, app)
			}
		}
		if len(ai) == 0 {
			return
		}
		m.Separator()
		m.Item(tr("终端里的 AI")).Disabled(true)
		for _, app := range ai {
			app := app
			name := cliName(app)
			if !app.InstalledCLI {
				m.Item(name).Trailing(tr("未安装")).Disabled(true)
				continue
			}
			if m.Item(name).Chosen() {
				a.createAndOpenTerm(app.ID, name)
			}
		}
	}, ui.PopoverMenuButtonOptions{
		At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd,
		Panel: func(p ui.Element) { p.Width(220).Radius(10) },
		Item:  func(it ui.Element) { it.Radius(5) },
	})
}

// cliName is what an AI app's command-line tool is called: Claude → Claude Code, else "<app> CLI".
func cliName(app protocol.AppEntry) string {
	low := strings.ToLower(app.Name)
	switch {
	case low == "claude":
		return "Claude Code"
	case low == "codex":
		return "Codex"
	case strings.HasSuffix(low, " cli"), strings.HasSuffix(low, " code"):
		return app.Name
	}
	return app.Name + " CLI"
}
