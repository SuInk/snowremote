package uiapp

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - 终端 (desktop)
//
// The connected computer's terminals as a column of sessions beside the open one, as in the design:
// the column has its own header (终端, the computer, and +), the open terminal its own (its title,
// folder and size, and 结束终端), and the screen sits on a dark rounded card. Terminals run on the
// computer, so they outlive this Mac's connection.

const termListWidth = 250

// termCardBg is the dark card the terminal's screen sits on, and the screen's own background.
var termCardBg = ui.Hex("#0C0C0D")

// renderMacTerminals is the desktop 终端 page while a computer is connected.
func (a *App) renderMacTerminals(c *ui.Context, rightInset float32) {
	t := c.Theme()
	a.ensureDefaultTerminal()
	c.OnShortcut(ui.Cmd, ui.KeyT, func() { a.createAndOpenTerm("shell", tr("终端")) })
	ui.Row(c).Grow(1).Basis(0).FillWidth().Children(func() {
		// The sessions.
		ui.Column(c).Width(termListWidth).Shrink(0).FillHeight().Children(func() {
			ui.Row(c).FillWidth().Height(desktopBarH).Shrink(0).Padding(0, 12, 0, 12).Gap(6).AlignItems(ui.Center).DragWindow().Children(func() {
				if a.sideHidden {
					a.renderHiddenSideControls(c)
				}
				back := ui.ButtonBase(c.Key("term-back-dev")).Size(26, 26).Radius(6).Shrink(0).Center().
					Label(tr("返回我的设备")).Tooltip(tr("返回我的设备")).FocusRing(false)
				if back.Hovered() {
					back.Background(t.Text.Alpha(0.07))
				}
				back.Children(func() { sf(c, "chevron.left", svgBack, 13).Color(t.Text.Alpha(0.85)) })
				if back.Clicked() {
					if a.conn != nil && a.snapshot.Host.HostID != "" {
						a.deviceSel = "pc:" + a.snapshot.Host.HostID
					}
					a.page = navDevices
				}
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, tr("终端")).FontSize(15).FontWeight(600).SingleLine()
					ui.Text(c, fmt.Sprintf(tr("在 %s 上一直运行"), a.hostDisplayName())).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})
				a.renderNewTermButton(c)
			})
			ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Padding(4, 8).Gap(2).Children(func() {
					for _, s := range a.snapshot.Sessions {
						a.renderTermRow(c, s)
					}
					if len(a.snapshot.Sessions) == 0 {
						ui.Text(c, tr("还没有终端。")).FontSize(12).TextColor(t.TextMuted).Padding(8, 10)
					}
				})
			})
			ui.Text(c, tr("终端跑在电脑上，这台 Mac 或手机断开后再连上，还能接着用。")).FontSize(11).LineHeight(1.5).
				TextColor(t.TextMuted).Padding(8, 16, 16, 16)
		})
		ui.Box(c).Width(0.5).FillHeight().Shrink(0).Background(t.Text.Alpha(0.07))

		// The open terminal.
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Children(func() {
			cur, ok := a.activeTermSession()
			ui.Row(c).FillWidth().Height(desktopBarH).Shrink(0).Padding(0, rightInset+16, 0, 16).Gap(10).AlignItems(ui.Center).DragWindow().Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					if !ok {
						return
					}
					ui.Text(c, cur.Title).FontSize(13).FontWeight(600).SingleLine()
					sub := shortHomePath(cur.Cwd)
					if cur.Cols > 0 && cur.Rows > 0 {
						if sub != "" {
							sub += " · "
						}
						sub += fmt.Sprintf("%d × %d", cur.Cols, cur.Rows)
					}
					if sub != "" {
						ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
					}
				})
				if ok && a.conn != nil {
					if macPillButton(c, "term-kill", tr("结束终端"), true).Clicked() {
						a.killTerm(cur.SessionID)
					}
				}
			})
			ui.Box(c).Grow(1).Basis(0).FillWidth().Margin(0, 8, 8, 0).Radius(12).Clip().Background(termCardBg).Children(func() {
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
	})
}

// renderHiddenSideControls is what stands for the sidebar while it is hidden: room for the traffic
// lights, the button that brings it back, and the computer capsule.
func (a *App) renderHiddenSideControls(c *ui.Context) {
	t := c.Theme()
	ui.Box(c).Width(56).Shrink(0)
	if sideToggleButton(c, "side-show", tr("展开侧栏")).Clicked() {
		a.sideHidden = false
	}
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

// renderTermRow is one session in the column: its app's tile, title, whether it runs and on how many
// devices, and what an AI in it is doing.
func (a *App) renderTermRow(c *ui.Context, s protocol.TermSessionInfo) {
	t := c.Theme()
	sel := s.SessionID == a.activeTermID
	row := ui.ButtonBase(c.Key("tsess-"+s.SessionID)).FillWidth().Padding(8, 10).Radius(8).Gap(10).AlignItems(ui.Center).
		Label(s.Title).FocusRing(false)
	switch {
	case sel:
		row.Background(macAccent(t).Alpha(0.22))
	case row.Hovered():
		row.Background(t.Text.Alpha(0.05))
	}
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
	row.Children(func() {
		if app, ok := a.termApp(s); ok {
			ui.Box(c).Size(28, 28).Radius(7).Clip().Shrink(0).Center().Children(func() { a.renderAppIcon(c, app, 28) })
		} else {
			ui.Box(c).Size(28, 28).Radius(7).Shrink(0).Center().Background(t.Text.Alpha(0.12)).Children(func() {
				sf(c, "apple.terminal", svgTerminal, 14).Color(t.Text.Alpha(0.6))
			})
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			fg := t.Text
			if !s.Running {
				fg = t.TextMuted
			}
			ui.Text(c, s.Title).FontSize(13).FontWeight(500).TextColor(fg).SingleLine()
			sub := termDoing(s)
			switch {
			case !s.Running:
				sub = tr("已结束")
			case s.Clients > 1:
				sub = fmt.Sprintf(tr("%s · %d 台设备在用"), sub, s.Clients)
			}
			ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		if st := a.termShown(s); st != aiNone && st != aiIdle {
			aiBadge(c, st)
		}
	})
	if row.Clicked() && !sel {
		a.attachRemoteTerm(s.SessionID, s.Title)
	}
}

// renderNewTermButton is + with its menu: a shell, then the AI that runs in a terminal, the ones the
// computer doesn't have grayed out.
func (a *App) renderNewTermButton(c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("term-new")).Size(30, 28).Radius(8).Shrink(0).Center().Label(tr("新建终端")).Tooltip(tr("新建终端") + " " + keyLabel("T")).FocusRing(false)
	b.Background(t.Text.Alpha(map[bool]float32{true: 0.16, false: 0.1}[b.Hovered()]))
	b.Children(func() { sf(c, "plus", svgPlus, 12).Color(t.Text) })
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
		At: ui.AnchorBottomStart, Self: ui.AnchorTopStart,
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

// macPillButton is a soft rounded toolbar button with text; danger tints it red.
func macPillButton(c *ui.Context, key, label string, danger bool) ui.Element {
	t := c.Theme()
	fg, bg := t.Text.Alpha(0.85), t.Text.Alpha(0.07)
	if danger {
		fg, bg = t.Danger, t.Danger.Alpha(0.15)
	}
	b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, 12).Radius(8).Shrink(0).Center().Label(label).FocusRing(false)
	if b.Hovered() {
		if danger {
			bg = t.Danger.Alpha(0.22)
		} else {
			bg = t.Text.Alpha(0.11)
		}
	}
	b.Background(bg)
	b.Children(func() { ui.Text(c, label).FontSize(12).TextColor(fg) })
	return b
}
