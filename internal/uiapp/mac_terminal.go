package uiapp

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - 终端 (desktop)
//
// The connected computer's terminals as tabs over the open one, on one card, with its folder, how busy
// the computer is, and its size in a line under it. Terminals run on the computer, so they outlive this
// Mac's connection.

// termBg is the card the terminal's screen sits on, and the screen's own background.
func termBg(dark bool) ui.Color {
	if dark {
		return ui.Hex("#17181D")
	}
	return ui.Hex("#FBFBFC")
}

// termInk is the color of its text.
func termInk(dark bool) ui.Color {
	if dark {
		return ui.Hex("#D3D6DE")
	}
	return ui.Hex("#2E3138")
}

// termTheme is a terminal's colors: quiet ones, that read for hours on termBg.
func termTheme(dark bool) *terminal.Theme {
	names := "#2E3138 #B83A3A #3B7D3F #8A6412 #2B69A8 #7D4BA0 #1F7A80 #7A7E89 #6B6F7A #C64444 #397C40 #8F6814 #3070B2 #8856AE #207980 #8E929C"
	if dark {
		names = "#2B2E37 #E08080 #93BF8B #D9B679 #86B3D9 #BFA0D4 #7FC1C4 #C5C8D1 #767A86 #F09A9A #A9D6A0 #EBCB8F #A0C8EC #CDB8E6 #9AD6D8 #F2F3F7"
	}
	th := &terminal.Theme{Foreground: termInk(dark), Background: termBg(dark)}
	for i, name := range strings.Fields(names) {
		th.Palette[i] = ui.Hex(name)
	}
	return th
}

// termFont is the system's monospaced font, its lines a little apart.
var termFont = terminal.Font{LineHeight: 1.2}

// renderMacTerminals is the desktop 终端 page while a computer is connected.
func (a *App) renderMacTerminals(c *ui.Context) {
	a.ensureDefaultTerminal()
	c.OnShortcut(ui.Cmd, ui.KeyT, func() { a.createAndOpenTerm("shell", tr("终端")) })
	sessions := a.snapshot.Sessions
	cur, ok := a.activeTermSession()
	room := a.termTabRoom(c)
	renderTermCard(c, func() {
		ui.Row(c.Key("term-tabs")).Role(ui.RoleTabList).Label(tr("终端")).Shrink(1).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
			for _, s := range sessions {
				a.renderTermTab(c, s, room/float32(len(sessions)))
			}
		})
		if a.conn != nil {
			a.renderNewTermButton(c)
		}
	}, func() {
		switch {
		case a.termWidget != nil:
			ui.Box(c).Grow(1).Basis(0).FillWidth().Padding(12, 14, 6, 16).Children(func() {
				terminal.View(c.Key("term-"+a.activeTermID), a.termWidget).Fill().AutoFocus()
			})
		case len(sessions) == 0 && a.conn != nil && a.termAwait == nil:
			ui.Column(c).Grow(1).Basis(0).FillWidth().Center().Gap(10).Children(func() {
				ui.Text(c, tr("没有打开的终端")).FontSize(13).TextColor(c.Theme().TextMuted)
				if macButton(c.Key("term-empty-new"), tr("新建终端"), true).Clicked() {
					a.createAndOpenTerm("shell", tr("终端"))
				}
			})
		default:
			ui.Column(c).Grow(1).Basis(0).FillWidth().Center().Children(func() { ui.Spinner(c) })
		}
	}, shortHomePath(cur.Cwd), func() {
		if ok && !cur.Running {
			termFootText(c, tr("已结束"))
		}
		if cur.Clients > 1 {
			termFootText(c, fmt.Sprintf(tr("%d 台设备在用"), cur.Clients))
		}
		if a.conn != nil && a.snapshot.Host.SystemStats {
			a.askSystemStats()
			if s := a.stats.now; a.stats.host == a.snapshot.Host.HostID && s.MemTotal > 0 {
				termFootText(c, fmt.Sprintf("CPU %.0f%%", s.CPU))
				termFootText(c, fmt.Sprintf("%s %.0f%%", tr("内存"), 100*float64(s.MemUsed)/float64(s.MemTotal)))
			}
		}
		if cur.Cols > 0 && cur.Rows > 0 {
			termFootText(c, fmt.Sprintf("%d × %d", cur.Cols, cur.Rows))
		}
	})
}

// renderTermCard is the page: a card with the tabs, what the chosen one shows, and a line under it with
// its folder and what else there is to say.
func renderTermCard(c *ui.Context, tabs, shown func(), folder string, foot func()) {
	t := c.Theme()
	ui.Column(c).Grow(1).Basis(0).FillWidth().Padding(4, 10, 10, 10).Children(func() {
		ui.Column(c).Grow(1).Basis(0).FillWidth().Radius(12).Clip().Background(termBg(t.Dark)).Border(0.5, t.Text.Alpha(0.12)).Children(func() {
			ui.Row(c).FillWidth().Height(42).Shrink(0).Padding(0, 8).Gap(4).AlignItems(ui.Center).Background(t.Text.Alpha(0.03)).Children(tabs)
			shown()
			ui.Row(c).FillWidth().Height(30).Shrink(0).Padding(0, 16).Gap(16).AlignItems(ui.Center).Children(func() {
				ui.Text(c, folder).FontSize(11.5).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
				foot()
			})
		})
	})
}

func termFootText(c *ui.Context, s string) {
	ui.Text(c, s).FontSize(11.5).TextColor(c.Theme().TextMuted).FontFeatures("tnum").Shrink(0).SingleLine()
}

// termTabRoom is how wide the tabs can be together.
func (a *App) termTabRoom(c *ui.Context) float32 {
	w, _ := c.Size()
	if !a.sideHidden {
		w -= a.sideWidth(w)
	}
	return w - 80
}

const termTabMax = 200

// renderTermTab is one terminal: its app's icon, its name, what an AI in it is doing, and × to end it.
// each is the room there is for one.
func (a *App) renderTermTab(c *ui.Context, s protocol.TermSessionInfo, each float32) {
	t := c.Theme()
	name, on := termTabName(s), s.SessionID == a.activeTermID
	tab := termTab(c, "tsess-"+s.SessionID, on, each)
	closes := each >= 92 || on && each >= 60
	hot := tab.Hovered()
	remove := false
	tab.Children(func() {
		b := termTabButton(c, name, firstNonEmpty(s.Title, name), shortHomePath(s.Cwd), on, func() {
			if app, ok := a.termApp(s); ok {
				a.renderAppIcon(c, app, 16)
				return
			}
			sf(c, "apple.terminal", svgTerminal, 13).Color(t.Text.Alpha(map[bool]float32{true: 0.8, false: 0.5}[on]))
		}, func() {
			st := a.termShown(s)
			switch {
			case !s.Running:
				ui.Text(c, tr("已结束")).FontSize(11.5).TextColor(t.TextMuted.Alpha(0.7)).Shrink(0).SingleLine()
			case st == aiNone || st == aiIdle:
			case each < 170: // its name first
				statusDotSmall(c, st.sideColor(t))
			default:
				ui.Text(c, st.sideText()).FontSize(11.5).TextColor(st.sideColor(t)).Shrink(0).SingleLine()
			}
		})
		b.ContextMenu(func(m *ui.Menu) {
			if m.Item(tr("拷贝目录")).Disabled(s.Cwd == "").Chosen() {
				c.WriteClipboard(s.Cwd)
			}
			m.Separator()
			if m.Item(tr("结束终端")).Danger().Chosen() {
				remove = true
			}
		})
		if b.Clicked() && !on {
			a.attachRemoteTerm(s.SessionID, s.Title)
		}
		if !closes {
			return
		}
		x := ui.ButtonBase(c.Key("close")).Size(18, 18).Radius(5).Margin(0, 5, 0, 0).Center().Shrink(0).
			Label(tr("结束终端") + " " + name).Tooltip(tr("结束终端")).FocusRing(false)
		if x.Hovered() {
			x.Background(t.Text.Alpha(0.12))
		}
		x.Children(func() {
			if on || hot || x.Focused() {
				sf(c, "xmark", svgClose, 8.5).Color(t.TextMuted)
			}
		})
		if x.Clicked() {
			remove = true
		}
	})
	if remove {
		a.askKillTerm(s)
	}
}

// termTab is a tab's box; its button and × go in it.
func termTab(c *ui.Context, key string, on bool, each float32) ui.Element {
	t := c.Theme()
	tab := ui.Row(c.Key(key)).Height(28).MaxWidth(max(34, min(termTabMax, each-4))).Shrink(1).MinWidth(0).Radius(7).AlignItems(ui.Center).Clip()
	switch {
	case on:
		tab.Background(t.Text.Alpha(0.1))
	case tab.Hovered():
		tab.Background(t.Text.Alpha(0.05))
	}
	return tab
}

func termTabButton(c *ui.Context, name, title, folder string, on bool, icon, end func()) ui.Element {
	t := c.Theme()
	tip := title
	if folder != "" {
		tip += " · " + folder
	}
	b := ui.ButtonBase(c.Key("tab")).Height(28).Padding(0, 10).Gap(7).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).
		Role(ui.RoleTab).AccessSelected(on).Label(name).Tooltip(tip).FocusRing(false)
	b.Children(func() {
		icon()
		col, weight := t.TextMuted, 400
		if on {
			col, weight = t.Text, 500
		}
		ui.Text(c, name).FontSize(12.5).FontWeight(weight).TextColor(col).SingleLine().Shrink(1).MinWidth(0)
		if end != nil {
			end()
		}
	})
	return b
}

// termTabName is what tells a terminal from the others: a shell's folder, unless that is home, and else its title.
func termTabName(s protocol.TermSessionInfo) string {
	title := firstNonEmpty(s.Title, s.Command, tr("终端"))
	if s.PresetID != "" && s.PresetID != "shell" || title != tr("终端") && title != "终端" {
		return title
	}
	if name := folderName(s.Cwd); name != "" && name != "~" {
		return name
	}
	return title
}

// folderName is the last part of a path, ~ for the home folder.
func folderName(p string) string {
	p = shortHomePath(strings.TrimRight(p, "/\\"))
	if i := strings.LastIndexAny(p, "/\\"); i >= 0 && i+1 < len(p) {
		return p[i+1:]
	}
	return p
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

// termAsk is a terminal about to be ended while something runs in it.
type termAsk struct {
	open     bool
	id, name string
}

// askKillTerm ends a terminal, at once when nothing runs in it.
func (a *App) askKillTerm(s protocol.TermSessionInfo) {
	if !s.Running || s.AtPrompt {
		a.killTerm(s.SessionID)
		return
	}
	a.termEnd = termAsk{open: true, id: s.SessionID, name: termTabName(s)}
}

func (a *App) renderTermEndSheet(c *ui.Context) {
	ask := &a.termEnd
	macDialog(c, &ask.open, fmt.Sprintf(tr("结束「%s」？"), ask.name), tr("该终端内正在运行的进程将一并终止。"), func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if macButton(c.Key("termend-cancel"), tr("取消"), false).Clicked() {
				ask.open = false
			}
			if dangerButton(c, "termend-go", tr("结束")) {
				ask.open = false
				a.killTerm(ask.id)
			}
		})
	})
}

// killTerm ends a terminal. The tab beside it opens in its place; the last one leaves none.
func (a *App) killTerm(id string) {
	if a.conn == nil {
		return
	}
	i := slices.IndexFunc(a.snapshot.Sessions, func(s protocol.TermSessionInfo) bool { return s.SessionID == id })
	active := id == a.activeTermID
	if active {
		a.closeActiveTermWidget()
	}
	_ = a.conn.KillTerm(id)
	a.forgetTermText(a.snapshot.Host.HostID, id)
	if i < 0 || !a.desktop {
		return
	}
	if a.termKilled == nil {
		a.termKilled = map[string]time.Time{}
	}
	a.termKilled[a.snapshot.Host.HostID+id] = time.Now()
	a.snapshot.Sessions = slices.Delete(slices.Clone(a.snapshot.Sessions), i, i+1) // it goes now, not once the computer says so
	a.autoSpawnedTerm = true
	if n := len(a.snapshot.Sessions); active && n > 0 && a.page == navTerminals {
		s := a.snapshot.Sessions[min(i, n-1)]
		a.attachRemoteTerm(s.SessionID, s.Title)
	}
}

// settleTerms takes out of what the computer lists the terminals just ended here, which it may have
// listed before it heard, and leaves the open one when that is gone.
func (a *App) settleTerms(s *protocol.StateSnapshot) {
	if !a.desktop {
		return
	}
	maps.DeleteFunc(a.termKilled, func(_ string, at time.Time) bool { return time.Since(at) > 5*time.Second }) // the numbers are used again
	s.Sessions = slices.DeleteFunc(s.Sessions, func(l protocol.TermSessionInfo) bool { _, gone := a.termKilled[s.Host.HostID+l.SessionID]; return gone })
	is := func(l protocol.TermSessionInfo) bool { return l.SessionID == a.activeTermID }
	if a.activeTermID != "" && slices.ContainsFunc(a.snapshot.Sessions, is) && !slices.ContainsFunc(s.Sessions, is) {
		a.closeActiveTermWidget()
		a.autoSpawnedTerm = true
	}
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

// renderNewTermButton is + with its menu: a shell, then the AI that runs in a terminal, the ones the
// computer doesn't have grayed out.
func (a *App) renderNewTermButton(c *ui.Context) {
	b := ui.ButtonBase(c.Key("term-new")).Size(28, 28).Radius(7).Center().Shrink(0).Label(tr("新建终端")).
		Tooltip(tr("新建终端") + " " + keyLabel("T")).FocusRing(false)
	if b.Hovered() {
		b.Background(c.Theme().Text.Alpha(0.07))
	}
	b.Children(func() { sf(c, "plus", svgPlus, 12.5).Color(c.Theme().Text.Alpha(0.75)) })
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
