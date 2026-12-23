package uiapp

import (
	"bytes"
	"errors"
	"fmt"
	"image/jpeg"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

// MARK: - Apps by computer
//
// The desktop 窗口 page lists the windows of every computer at once, a section each, the connected
// one first, as the phones' home page does. Besides the one connection this app drives, it keeps a
// light one ("peek") to each other online computer, only to list its windows and show their stills.
// A peek never asks for a pairing code or approval: only computers that already trust this Mac are
// peeked. Opening one of their windows connects to that computer as usual, and the window opens.
//
// Which windows show follows the phones' rule: AI apps unless taken off, any other app once added
// (UserSettings.HomePinned / HomeHidden). The rest are under 其他窗口.

const (
	peekRetry     = 30 * time.Second // a peek that failed is tried again after this
	peekIdleClose = time.Minute      // peeks close once the 窗口 page hasn't been shown for this long
)

// peekHost is a light connection to another computer, to list its windows.
type peekHost struct {
	id, name, ep string
	gen          uint64
	cli          *clientconn.Client // nil while connecting, and after it failed
	snap         protocol.StateSnapshot
	listed       bool      // a snapshot arrived
	failedAt     time.Time // when it last failed; zero while it hasn't
	untrusted    bool      // it wants a pairing code: not tried again
	thumbState             // its windows' stills
}

// peekState lives on App.
type peekState struct {
	peeks     map[string]*peekHost // by computer ID
	peekGen   uint64
	peekShown time.Time // when the 窗口 page last listed the computers
}

// homeComputer is a computer whose windows the 窗口 page lists.
type homeComputer struct {
	id, name string
	main     bool      // the connected computer
	peek     *peekHost // nil for the connected one
	snap     protocol.StateSnapshot
}

// onHome is whether an app's windows show on the 窗口 page: AI apps unless taken off, any other
// app once added; never terminals.
func (a *App) onHome(app protocol.AppEntry) bool {
	if app.Category == protocol.CategoryTerminal {
		return false
	}
	if slices.Contains(a.settings.HomePinned, app.ID) {
		return true
	}
	return app.Category == protocol.CategoryAICoding && !slices.Contains(a.settings.HomeHidden, app.ID)
}

// setOnHome adds an app to the 窗口 page or takes it off, and remembers it.
func (a *App) setOnHome(app protocol.AppEntry, on bool) {
	pinned := slices.DeleteFunc(slices.Clone(a.settings.HomePinned), func(id string) bool { return id == app.ID })
	hidden := slices.DeleteFunc(slices.Clone(a.settings.HomeHidden), func(id string) bool { return id == app.ID })
	ai := app.Category == protocol.CategoryAICoding
	switch {
	case on && !ai:
		pinned = append(pinned, app.ID)
	case !on && ai:
		hidden = append(hidden, app.ID)
	}
	a.settings.HomePinned, a.settings.HomeHidden = pinned, hidden
	a.saveSettings()
}

// homeComputers is every computer with windows to list: the connected one first, then the peeked
// ones by name.
func (a *App) homeComputers() []homeComputer {
	var list []homeComputer
	if a.conn != nil {
		list = append(list, homeComputer{id: a.snapshot.Host.HostID, name: a.hostDisplayName(), main: true, snap: a.snapshot})
	}
	var peeked []homeComputer
	for _, p := range a.peeks {
		if p.cli == nil || !p.listed || (a.conn != nil && p.snap.Host.HostID == a.snapshot.Host.HostID) {
			continue
		}
		peeked = append(peeked, homeComputer{id: p.id, name: p.name, peek: p, snap: p.snap})
	}
	sort.Slice(peeked, func(i, j int) bool {
		if peeked[i].name != peeked[j].name {
			return peeked[i].name < peeked[j].name
		}
		return peeked[i].id < peeked[j].id
	})
	return append(list, peeked...)
}

// syncPeeks keeps a peek open at each online computer other than the connected one, and closes the
// peeks of computers no longer listed. It is called while the 窗口 page renders.
func (a *App) syncPeeks(online []sideComputer) {
	a.peekShown = time.Now()
	want := map[string]sideComputer{}
	for _, sc := range online {
		if sc.id == "" || sc.ep == "" || sc.server || a.sideConnected(sc) {
			continue
		}
		if _, dup := want[sc.id]; !dup {
			want[sc.id] = sc
		}
	}
	for id, p := range a.peeks {
		sc, ok := want[id]
		if !ok || sc.ep != p.ep {
			a.stopPeek(id)
		}
	}
	for id, sc := range want {
		p := a.peeks[id]
		switch {
		case p == nil:
			a.startPeek(sc)
		case p.cli == nil && !p.failedAt.IsZero() && !p.untrusted && time.Since(p.failedAt) > peekRetry:
			a.stopPeek(id)
			a.startPeek(sc)
		}
	}
}

// reapPeeks closes every peek once the 窗口 page has been away for a while; called every frame.
func (a *App) reapPeeks() {
	if len(a.peeks) > 0 && time.Since(a.peekShown) > peekIdleClose {
		a.stopAllPeeks()
	}
}

func (a *App) stopAllPeeks() {
	for id := range a.peeks {
		a.stopPeek(id)
	}
}

func (a *App) stopPeek(id string) {
	p := a.peeks[id]
	if p == nil {
		return
	}
	delete(a.peeks, id)
	if p.cli != nil {
		cli := p.cli
		p.cli = nil
		go func() { _ = cli.Close() }()
	}
}

// peekCurrent is the peek at id while it is still gen; on the UI thread.
func (a *App) peekCurrent(id string, gen uint64) *peekHost {
	if p := a.peeks[id]; p != nil && p.gen == gen {
		return p
	}
	return nil
}

func (a *App) startPeek(sc sideComputer) {
	if a.peeks == nil {
		a.peeks = map[string]*peekHost{}
	}
	a.peekGen++
	p := &peekHost{id: sc.id, name: sc.name, ep: sc.ep, gen: a.peekGen}
	a.peeks[sc.id] = p
	id, gen := sc.id, p.gen
	eps := sc.eps
	if len(eps) == 0 {
		eps = []string{sc.ep}
	}
	go func() {
		fail := func(untrusted bool) {
			a.runUI(func() {
				if p := a.peekCurrent(id, gen); p != nil {
					p.cli, p.listed = nil, false
					p.failedAt, p.untrusted = time.Now(), untrusted
				}
			})
		}
		ep, preConn, preVia := clientconn.RaceEndpoints(a.scanCtx, eps)
		if ep == "" {
			fail(false)
			return
		}
		cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
			Endpoint:            ep,
			Store:               a.authStore,
			ForceTCP:            true, // stills and lists only: no need for the UDP path
			PreDialedConn:       preConn,
			PreDialedViaTailnet: preVia,
			Callbacks: clientconn.Callbacks{
				OnSnapshot: func(s protocol.StateSnapshot) {
					a.runUI(func() {
						if p := a.peekCurrent(id, gen); p != nil {
							p.snap, p.listed = s, true
						}
					})
				},
				OnThumbnail: func(th protocol.WindowThumbnail) {
					img, err := jpeg.Decode(bytes.NewReader(th.JPEG))
					if err != nil {
						return
					}
					bmp := ui.NewBitmap(img)
					a.runUI(func() {
						if p := a.peekCurrent(id, gen); p != nil {
							if p.thumbs == nil {
								p.thumbs = map[uint32]*ui.Bitmap{}
							}
							p.thumbs[th.WindowID] = bmp
						}
					})
				},
				OnDisconnect: func(error) { fail(false) },
			},
		})
		if err != nil {
			var denied *clientconn.ErrPairingDenied
			fail(errors.Is(err, clientconn.ErrPINRequired) || errors.As(err, &denied) || strings.Contains(err.Error(), "同一账号"))
			return
		}
		a.runUI(func() {
			p := a.peekCurrent(id, gen)
			if p == nil || (a.conn != nil && snap.Host.HostID == a.snapshot.Host.HostID) {
				// Stopped meanwhile, or it is the computer this app is connected to.
				go func() { _ = cli.Close() }()
				if p != nil {
					delete(a.peeks, id)
				}
				return
			}
			p.cli, p.snap, p.listed, p.failedAt = cli, snap, true, time.Time{}
			if snap.Host.Hostname != "" && p.name == "" {
				p.name = snap.Host.Hostname
			}
		})
	}()
}

// maybeRequestPeekThumbnails asks a peeked computer for stills of the windows the page shows.
func (a *App) maybeRequestPeekThumbnails(p *peekHost, ids []uint32) {
	if p.cli == nil || len(ids) == 0 {
		return
	}
	missing := false
	for _, id := range ids {
		if !p.thumbSeen[id] {
			missing = true
		}
	}
	if !missing && time.Since(p.thumbAt) < thumbRefresh {
		return
	}
	p.thumbAt = time.Now()
	p.thumbSeen = make(map[uint32]bool, len(ids))
	for _, id := range ids {
		p.thumbSeen[id] = true
	}
	_ = p.cli.GetThumbnails(ids, thumbMaxWidth)
	// Come back when the next refresh is due, even if nothing else redraws the page.
	go func() {
		time.Sleep(thumbRefresh + 100*time.Millisecond)
		a.runUI(func() {})
	}()
}

// homeWindows is a computer's windows whose app keep says, matching the search q.
func homeWindows(hc homeComputer, q string, keep func(protocol.AppEntry) bool) []appWinItem {
	var out []appWinItem
	for _, app := range hc.snap.Apps {
		if app.Category == protocol.CategoryTerminal || !keep(app) {
			continue
		}
		for _, w := range app.Windows {
			if q != "" && !windowMatchesQuery(app, w, q) {
				continue
			}
			cp := w
			out = append(out, appWinItem{app: app, win: &cp})
		}
	}
	// AI apps first, then by app and window, so tiles keep their places.
	sort.SliceStable(out, func(i, j int) bool {
		ai, aj := out[i].app.Category == protocol.CategoryAICoding, out[j].app.Category == protocol.CategoryAICoding
		if ai != aj {
			return ai
		}
		if out[i].app.Name != out[j].app.Name {
			return strings.ToLower(out[i].app.Name) < strings.ToLower(out[j].app.Name)
		}
		return out[i].win.WindowID < out[j].win.WindowID
	})
	return out
}

// peeksLoading is how many other computers' windows are still being listed.
func (a *App) peeksLoading() int {
	n := 0
	for _, p := range a.peeks {
		if p.cli == nil && p.failedAt.IsZero() {
			n++
		}
	}
	return n
}

// idleAIApps is a computer's AI apps on the page that are installed and have no window open.
func (a *App) idleAIApps(hc homeComputer, q string) []protocol.AppEntry {
	var out []protocol.AppEntry
	for _, app := range hc.snap.Apps {
		if app.Category != protocol.CategoryAICoding || len(app.Windows) > 0 || !a.onHome(app) {
			continue
		}
		if !app.InstalledGUI && !app.InstalledCLI {
			continue
		}
		if q != "" && !appMatchesQuery(app, q) {
			continue
		}
		out = append(out, app)
	}
	return out
}

// renderDesktopWindowsHome is the desktop 窗口 page under the search field: a section per
// computer, then 其他窗口.
func (a *App) renderDesktopWindowsHome(c *ui.Context, q string) {
	t := c.Theme()
	online := a.sidebarComputers()
	a.syncPeeks(online)
	a.maybeRequestThumbnails()
	comps := a.homeComputers()
	multi := len(comps) > 1

	if n := a.peeksLoading(); n > 0 {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Spinner(c).Size(12, 12)
			ui.Textf(c, tr("正在列出另外 %d 台电脑的窗口…"), n).FontSize(12).TextColor(t.TextMuted)
		})
	}

	shown := 0
	for _, hc := range comps {
		hc := hc
		wins := homeWindows(hc, q, a.onHome)
		idle := a.idleAIApps(hc, q)
		if hc.peek != nil {
			var ids []uint32
			for _, it := range wins {
				if !it.win.Minimized {
					ids = append(ids, it.win.WindowID)
				}
			}
			a.maybeRequestPeekThumbnails(hc.peek, ids)
		}
		if len(wins) == 0 && len(idle) == 0 && !(hc.main && !multi) {
			continue
		}
		shown += len(wins)
		ui.Column(c.Key("home-pc-" + hc.id)).FillWidth().Gap(10).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Padding(0, 2).AlignItems(ui.Center).Children(func() {
				title := tr("AI 编程")
				if multi {
					computerBadge(c, false, true, 18)
					title = hc.name
				}
				ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(t.Text.Alpha(0.85)).SingleLine().Shrink(1).MinWidth(0)
				if hc.main && multi {
					ui.Box(c).Padding(1, 6).Radius(8).Background(t.Success.Alpha(0.14)).Children(func() {
						ui.Text(c, tr("已连接")).FontSize(10.5).FontWeight(600).TextColor(t.Success)
					})
				}
				ui.Spacer(c)
				if hc.id == comps[0].id {
					ui.PopoverMenuButton(c.Key("home-apps"), tr("首页显示的应用"), func(m *ui.Menu) { a.buildHomeAppsMenu(m, comps) })
				}
				if len(idle) > 0 {
					ui.PopoverMenuButton(c.Key("home-launch-"+hc.id), tr("启动 AI 应用"), func(m *ui.Menu) {
						for _, app := range idle {
							app := app
							if m.Item(app.Name).Chosen() {
								a.launchHomeApp(c, hc, app)
							}
						}
					})
				}
			})
			if len(wins) == 0 {
				msg := tr("没有打开的 AI 应用窗口")
				if q != "" {
					msg = tr("没有匹配的应用或窗口")
				}
				ui.Text(c, msg).FontSize(12.5).TextColor(t.TextMuted).Padding(2, 4)
				return
			}
			a.renderHomeGrid(c, hc, wins, false)
		})
	}

	// Windows of apps not on the page, folded away.
	others := 0
	for _, hc := range comps {
		others += len(homeWindows(hc, q, func(app protocol.AppEntry) bool { return !a.onHome(app) }))
	}
	if shown == 0 && others == 0 && len(comps) <= 1 {
		return
	}
	if others > 0 {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Text(c, tr("其他窗口")).FontSize(13).FontWeight(600).TextColor(t.Text.Alpha(0.85)).Padding(0, 2).
				Tooltip(tr("右键点窗口，可以把它的应用加到上面。"))
			for _, hc := range comps {
				wins := homeWindows(hc, q, func(app protocol.AppEntry) bool { return !a.onHome(app) })
				if len(wins) == 0 {
					continue
				}
				if hc.peek != nil {
					var ids []uint32
					for _, it := range wins {
						if !it.win.Minimized {
							ids = append(ids, it.win.WindowID)
						}
					}
					a.maybeRequestPeekThumbnails(hc.peek, ids)
				}
				if multi {
					ui.Text(c, hc.name).FontSize(12.5).TextColor(t.TextMuted).Padding(4, 4, 0, 4)
				}
				a.renderHomeGrid(c, hc, wins, true)
			}
		})
	}
}

// buildHomeAppsMenu lists the apps the page can show, across the computers, each with a check.
func (a *App) buildHomeAppsMenu(m *ui.Menu, comps []homeComputer) {
	seen := map[string]bool{}
	var apps []protocol.AppEntry
	for _, hc := range comps {
		for _, app := range hc.snap.Apps {
			if app.Category == protocol.CategoryTerminal || seen[app.ID] {
				continue
			}
			if app.Category != protocol.CategoryAICoding && len(app.Windows) == 0 {
				continue
			}
			if app.Category == protocol.CategoryAICoding && len(app.Windows) == 0 && !app.InstalledGUI && !app.InstalledCLI {
				continue
			}
			seen[app.ID] = true
			apps = append(apps, app)
		}
	}
	sort.SliceStable(apps, func(i, j int) bool {
		ai, aj := apps[i].Category == protocol.CategoryAICoding, apps[j].Category == protocol.CategoryAICoding
		if ai != aj {
			return ai
		}
		return strings.ToLower(apps[i].Name) < strings.ToLower(apps[j].Name)
	})
	if len(apps) == 0 {
		m.Item(tr("没有可选的应用")).Disabled(true)
		return
	}
	lastAI := true
	for i, app := range apps {
		app := app
		ai := app.Category == protocol.CategoryAICoding
		if i > 0 && lastAI && !ai {
			m.Separator()
		}
		lastAI = ai
		on := a.onHome(app)
		if m.Item(app.Name).Checked(on).Chosen() {
			a.setOnHome(app, !on)
		}
	}
	m.Separator()
	m.Item(tr("AI 应用默认显示，其他应用打开后才能加进来。")).Disabled(true)
}

// renderHomeGrid shows a computer's windows as tiles: AI apps three across with a large still,
// other windows four across and smaller.
func (a *App) renderHomeGrid(c *ui.Context, hc homeComputer, items []appWinItem, small bool) {
	minW, most := float32(240), 3
	if small {
		minW, most = 170, 4
	}
	cols := int((a.mainWidth(c) - 48) / minW)
	cols = max(1, min(cols, most))
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		for i := 0; i < len(items); i += cols {
			ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Start).Children(func() {
				for j := 0; j < cols; j++ {
					if i+j >= len(items) {
						ui.Box(c).Grow(1).Basis(0)
						continue
					}
					a.renderHomeTile(c, hc, items[i+j], small)
				}
			})
		}
	})
}

// cleanWindowTitle trims whitespace and invisible directional marks macOS puts around English names in CJK locales.
func cleanWindowTitle(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return r <= ' ' || r == '\u00a0' || r == '\u200e' || r == '\u200f' ||
			(r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069') || r == '\ufeff'
	})
}

// homeWindowSubtitle picks a clean subtitle for a window tile without repeating app.Name twice.
func homeWindowSubtitle(app protocol.AppEntry, win protocol.WindowInfo) string {
	if win.Minimized {
		return tr("已最小化")
	}
	title := cleanWindowTitle(win.Title)
	if title != "" && !strings.EqualFold(title, cleanWindowTitle(app.Name)) {
		return title
	}
	if len(app.Windows) > 1 {
		for i, w := range app.Windows {
			if w.WindowID == win.WindowID {
				return fmt.Sprintf(tr("窗口 %d"), i+1)
			}
		}
	}
	if win.Bounds.Width > 0 && win.Bounds.Height > 0 {
		return fmt.Sprintf("%.0f × %.0f", win.Bounds.Width, win.Bounds.Height)
	}
	return tr("主窗口")
}

// renderHomeTile is a window's tile: its still on top, then its app and title. The window in
// front on the computer is ringed in the accent; a click opens the window here.
func (a *App) renderHomeTile(c *ui.Context, hc homeComputer, it appWinItem, small bool) {
	t := c.Theme()
	win, app := *it.win, it.app
	sub := homeWindowSubtitle(app, win)
	tile := ui.ButtonBase(c.Key(fmt.Sprintf("htile-%s-%d", hc.id, win.WindowID))).Grow(1).Basis(0).MinWidth(0).
		AlignItems(ui.Stretch).Label(app.Name + " " + sub).FocusRing(false)
	tile.ContextMenu(func(m *ui.Menu) { a.buildHomeTileMenu(m, hc, app, win) })
	thumbs := a.thumbs
	if hc.peek != nil {
		thumbs = hc.peek.thumbs
	}
	h := float32(176)
	if small {
		h = 120
	}
	borderW := float32(1)
	ring := t.Text.Alpha(0.08)
	switch {
	case win.Focused && hc.main && !small:
		borderW, ring = 2, macAccent(t)
	case tile.Hovered():
		borderW, ring = 1.5, t.Text.Alpha(0.22)
	}
	tile.Children(func() {
		ui.Column(c).FillWidth().Gap(small8(small)).Children(func() {
			shot := ui.Box(c).FillWidth().Height(h).Radius(10).Clip().Background(secondaryFill(t)).Border(borderW, ring)
			shot.Children(func() {
				switch bmp := thumbs[win.WindowID]; {
				case win.Minimized:
					ui.Box(c).Fill().Center().Children(func() {
						ui.Text(c, tr("已最小化")).FontSize(11).TextColor(t.TextMuted)
					})
				case bmp != nil:
					ui.Image(c, bmp).Fill().Fit(ui.Cover).ObjectPosition(0.5, 0).Label(app.Name + tr(" 窗口预览"))
				default:
					ui.Box(c).Fill().Center().Children(func() { a.renderAppIcon(c, app, 36) })
				}
			})
			if small {
				ui.Column(c).FillWidth().Gap(2).Padding(0, 2).Children(func() {
					ui.Text(c, app.Name).FontSize(13).FontWeight(500).SingleLine()
					ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
				})
				return
			}
			ui.Row(c).FillWidth().Gap(8).Padding(0, 2).AlignItems(ui.Center).Children(func() {
				a.renderAppIcon(c, app, 22)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, app.Name).FontSize(13).FontWeight(500).SingleLine()
					ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
				})
				if hc.main {
					aiBadge(c, a.windowShown(win))
				}
			})
		})
	})
	if tile.Clicked() {
		a.openHomeWindow(hc, win, false)
	}
}

func small8(small bool) float32 {
	if small {
		return 8
	}
	return 10
}

// buildHomeTileMenu is what a window's tile offers on a right click.
func (a *App) buildHomeTileMenu(m *ui.Menu, hc homeComputer, app protocol.AppEntry, win protocol.WindowInfo) {
	if m.Item(tr("打开")).Shortcut(0, ui.KeyEnter).Chosen() {
		a.openHomeWindow(hc, win, false)
	}
	if m.Item(tr("仅观看（不操作）")).Chosen() {
		a.openHomeWindow(hc, win, true)
	}
	if hc.main {
		m.Separator()
		if m.Item(tr("在电脑上置于最前")).Chosen() && a.conn != nil {
			_ = a.conn.FocusWindow(win.WindowID)
		}
		m.Submenu(tr("调整窗口尺寸"), func(sub *ui.Menu) {
			if sub.Item(tr("还原原始尺寸")).Chosen() && a.conn != nil {
				_ = a.conn.RestoreWindows(win.WindowID)
			}
			sub.Separator()
			for _, sz := range [][2]float64{{1280, 800}, {1440, 900}, {1680, 1050}, {1920, 1080}} {
				w, h := sz[0], sz[1]
				if sub.Item(fmt.Sprintf("%.0f × %.0f", w, h)).Chosen() {
					a.ResizeRemoteWindowTo(win.WindowID, w, h)
				}
			}
		})
	}
	if m.Item(tr("拷贝窗口标题")).Chosen() && a.hasSvc {
		title := win.Title
		if title == "" {
			title = app.Name
		}
		a.services.WriteClipboard(title)
	}
	m.Separator()
	if hc.main && app.InstalledCLI {
		if m.Item(fmt.Sprintf(tr("在终端里打开 %s"), cliName(app))).Chosen() {
			a.createAndOpenTerm(app.ID, cliName(app))
		}
	}
	if a.onHome(app) {
		if m.Item(fmt.Sprintf(tr("不在首页显示「%s」"), app.Name)).Chosen() {
			a.setOnHome(app, false)
		}
	} else if m.Item(fmt.Sprintf(tr("把「%s」加到首页"), app.Name)).Chosen() {
		a.setOnHome(app, true)
	}
}

// openHomeWindow opens a window of a listed computer: at once on the connected one; for another,
// this app connects to it first and the window opens once it is connected.
func (a *App) openHomeWindow(hc homeComputer, win protocol.WindowInfo, viewOnly bool) {
	if a.settings.ViewOnly != viewOnly {
		a.settings.ViewOnly = viewOnly
		a.saveSettings()
	}
	if hc.main {
		a.openWindowForLayout(win)
		return
	}
	p := hc.peek
	if p == nil {
		return
	}
	ep := p.ep
	a.stopPeek(p.id)
	a.selectedHostID = ep
	a.endpointInput = ep
	a.connectToEndpoint(ep)
	a.autoOpenWinID = win.WindowID
	a.page = navWindows
}

// launchHomeApp starts an AI app on a listed computer: its window, or its CLI in a terminal on the
// connected computer.
func (a *App) launchHomeApp(c *ui.Context, hc homeComputer, app protocol.AppEntry) {
	switch {
	case app.InstalledGUI && hc.main && a.conn != nil:
		_ = a.conn.LaunchApp(app.ID, "")
		c.Toast(tr("正在电脑上启动 ") + app.Name)
	case app.InstalledGUI && hc.peek != nil && hc.peek.cli != nil:
		_ = hc.peek.cli.LaunchApp(app.ID, "")
		c.Toast(tr("正在电脑上启动 ") + app.Name)
	case app.InstalledCLI && hc.main:
		a.createAndOpenTerm(app.ID, app.Name)
	}
}

// openWindowForLayout opens a window as the layout shows windows: as it is on the desktop, with the
// phone's handheld console otherwise.
func (a *App) openWindowForLayout(win protocol.WindowInfo) {
	if a.desktop {
		a.openWindowStreamWithMode(win, ConvertColumnSlice)
		return
	}
	a.openWindowStream(win, false)
}
