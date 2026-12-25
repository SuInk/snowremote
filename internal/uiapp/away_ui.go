package uiapp

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// MARK: - A computer that is away
//
// Its pages show what was last seen of it (records.go), and waking it is one click away. What was
// clicked (its desktop, a terminal, a window) opens once it is up.

// wakeWish is what to open once a woken computer is up.
type wakeWish struct {
	host    string
	page    navPage
	desktop bool
	term    *SavedTerminal
	window  uint32
}

// wakeAndOpen wakes the computer, and goes to pg once it is up.
func (a *App) wakeAndOpen(d sideDevice, pg navPage) { a.wakeFor(d, wakeWish{page: pg}) }

func (a *App) wakeFor(d sideDevice, w wakeWish) {
	id := d.offline.DeviceID
	if !a.canWake(id) {
		a.pendingToast = tr("它不在线，也没法从这里唤醒。它上线后再点一次。")
		return
	}
	w.host = id
	a.wakeWant = w
	a.wakeComputer(id, d.name)
}

// savedWhen is how old something kept is: 2 小时前.
func savedWhen(at time.Time) string { return firstNonEmpty(offlineAgoText(at.Unix()), tr("刚刚")) }

// renderOfflineHome is the 主页 of a computer that is away: its last picture, the terminals it had
// open, and how it was reached.
func (a *App) renderOfflineHome(c *ui.Context, d sideDevice) {
	t := c.Theme()
	id := d.offline.DeviceID
	screen := a.screenOf(id)
	wall := a.wallpaperOf(id)
	aspect := float32(16.0 / 10)
	if wall != nil {
		if w, h := wall.Size(); w > 0 && h > 0 {
			aspect = float32(w) / float32(h)
		}
	} else if screen != nil {
		if w, h := screen.bmp.Size(); w > 0 && h > 0 {
			aspect = float32(w) / float32(h)
		}
	}
	w, h, stacked := a.stageSize(c, aspect)
	stage := func() {
		ui.Box(c).Size(w, h).Radius(12).Clip().Background(ui.Hex("#141416")).Border(0.5, t.Text.Alpha(0.12)).Children(func() {
			if wall != nil {
				ui.Image(c, wall).Absolute().Fill().Fit(ui.Cover).Label(tr("桌面壁纸"))
				ui.Box(c).Absolute().Fill().Background(ui.RGBA(0, 0, 0, 0.45))
			} else if screen != nil {
				ui.Image(c, screen.bmp).Absolute().Fill().Fit(ui.Contain).Label(tr("上次的画面"))
				ui.Box(c).Absolute().Fill().Background(ui.RGBA(0, 0, 0, 0.55))
				ui.Box(c).Absolute().Left(12).Top(12).Padding(4, 9).Radius(8).Background(ui.RGBA(0, 0, 0, 0.6)).Children(func() {
					ui.Text(c, fmt.Sprintf(tr("%s的画面"), savedWhen(screen.at))).FontSize(12).TextColor(ui.RGB(255, 255, 255)).SingleLine()
				})
			}
			ui.Column(c).Absolute().Fill().Center().Padding(0, 24).Gap(12).Children(func() {
				ui.Text(c, tr("不在线，可能睡着了，或没打开 AnyRemote")).FontSize(13.5).FontWeight(500).
					TextColor(ui.RGB(255, 255, 255)).TextAlign(ui.Center)
				if !a.canWake(id) {
					return
				}
				label := tr("唤醒并进入桌面")
				if a.isWaking(id) {
					label = tr("正在唤醒…")
				}
				if barButton(c, "off-wake", "power", svgPower, label, "blue").Clicked() {
					a.wakeFor(d, wakeWish{desktop: true})
				}
				if a.isWaking(id) {
					ui.Text(c, tr("它上线后会自动连上，关机的电脑可能要等一两分钟。")).FontSize(12).
						TextColor(ui.RGBA(255, 255, 255, 0.75)).TextAlign(ui.Center)
				}
			})
		})
	}
	cards := func() {
		if terms := a.settings.LastTerminals[id]; len(terms) > 0 {
			railCard(c, func() {
				railTitle(c, tr("上次开着"))
				for i := len(terms) - 1; i >= 0 && i >= len(terms)-4; i-- {
					s := terms[i]
					if railRow(c, "off-term-"+s.ID, "apple.terminal", svgTerminal, s.Name, "").Clicked() {
						a.awayTerm = s.ID
						a.deviceSel, a.page = d.key, navTerminals
					}
				}
			})
		}
		railCard(c, func() {
			railTitle(c, tr("连接"))
			if conn := a.connOf(id); conn != nil && conn.Route != "" {
				railPair(c, tr("路径"), conn.Route)
			}
			railPair(c, tr("上次在线"), firstNonEmpty(offlineAgoText(d.offline.LastSeen), tr("不清楚")))
		})
	}
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(20).Children(func() {
			if stacked {
				ui.Column(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() { stage(); cards() })
				return
			}
			ui.Row(c).FillWidth().Gap(18).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Children(stage)
				ui.Column(c).Width(desktopRightRailW).Shrink(0).Gap(12).Children(cards)
			})
		})
	})
}

// renderAwayPage is any other page of a computer that is away.
func (a *App) renderAwayPage(c *ui.Context, d sideDevice) {
	switch a.page {
	case navChat:
		a.renderMacChat(c)
	case navTerminals:
		a.renderAwayTerminals(c, d)
	case navWindows:
		a.renderAwayWindows(c, d)
	default:
		msg := tr("它上线后才能看它的文件")
		if a.page == navPorts {
			a.renderMacPorts(c)
			return
		}
		a.renderAwayNote(c, msg)
	}
}

func (a *App) renderAwayNote(c *ui.Context, msg string) {
	ui.Column(c).Grow(1).Basis(0).FillWidth().Center().Padding(0, 40, 40, 40).Children(func() {
		ui.Text(c, msg).FontSize(13).TextColor(c.Theme().TextMuted).TextAlign(ui.Center)
	})
}

// renderAwayTerminals is the terminals it had open, with the text of those opened here, to read only.
func (a *App) renderAwayTerminals(c *ui.Context, d sideDevice) {
	t := c.Theme()
	id, q := d.offline.DeviceID, queryOf(a.termQuery)
	texts := a.termTextsOf(id)
	var list []SavedTerminal
	for _, s := range a.settings.LastTerminals[id] {
		if nameMatches(s.Name+" "+texts[s.ID].Cwd, q) {
			list = append(list, s)
		}
	}
	if a.pageSort("terms", termSorts()) == "name" {
		byText(list, func(s SavedTerminal) string { return s.Name })
	}
	if len(list) == 0 {
		msg := tr("上次连接时没有开着的终端")
		if q != "" {
			msg = tr("没有符合的终端")
		}
		a.renderAwayNote(c, msg)
		return
	}
	cur := list[len(list)-1]
	if i := slices.IndexFunc(list, func(s SavedTerminal) bool { return s.ID == a.awayTerm }); i >= 0 {
		cur = list[i]
	}
	text := texts[cur.ID]
	renderTermColumns(c, func() {
		ui.Text(c, tr("上次开着")).FontSize(12).FontWeight(600).TextColor(t.TextMuted).Padding(2, 8, 4, 8).SingleLine()
		for _, s := range list {
			sub := shortHomePath(texts[s.ID].Cwd)
			if termListRow(c, "away-term-"+s.ID, s.Name, firstNonEmpty(sub, tr("上次开着")), s.ID == cur.ID, nil, nil).Clicked() {
				a.awayTerm = s.ID
			}
		}
	}, func() {
		termHeader(c, cur.Name, shortHomePath(text.Cwd), func() {
			if a.canWake(id) {
				label := tr("唤醒后接着用")
				if a.isWaking(id) {
					label = tr("正在唤醒…")
				}
				if barButton(c, "away-term-go", "", nil, label, "blue").Clicked() {
					a.wakeFor(d, wakeWish{page: navTerminals, term: &cur})
				}
			}
		})
		ui.Column(c).Grow(1).Basis(0).FillWidth().Radius(12).Clip().Background(termCardBg).Children(func() {
			note := tr("这个终端没在这台 Mac 上打开过，没有存下内容")
			if text.Text != "" {
				note = fmt.Sprintf(tr("%s的内容，只能看"), savedWhen(text.At))
			}
			ui.Text(c, note).FontSize(12).TextColor(ui.RGBA(235, 235, 245, 0.6)).Padding(10, 14, 6, 14)
			if text.Text == "" {
				return
			}
			if a.awayScrollOf != id+cur.ID { // from its end, as it was left
				a.awayScrollOf = id + cur.ID
				a.awayScroll = ui.ScrollState{Y: 1e9}
			}
			ui.Scroll(c.Key("away-text-" + cur.ID)).Grow(1).Basis(0).FillWidth().TrackScroll(&a.awayScroll).Children(func() {
				ui.Text(c, text.Text).FontSize(12.5).LineHeight(1.4).Font("monospace").TextColor(ui.RGBA(235, 235, 245, 0.75)).
					Padding(2, 14, 14, 14).Selectable()
			})
		})
	})
}

// renderAwayWindows is the windows it had open; one clicked opens once it is up.
func (a *App) renderAwayWindows(c *ui.Context, d sideDevice) {
	t := c.Theme()
	id, q := d.offline.DeviceID, queryOf(a.searchQuery)
	kept := a.windowsOf(id)
	var wins []*savedWindow
	if kept != nil {
		for i := range kept.Windows {
			if w := &kept.Windows[i]; nameMatches(w.App+" "+w.Title, q) {
				wins = append(wins, w)
			}
		}
	}
	if len(wins) == 0 {
		msg := tr("上次连接时没有开着的窗口")
		if q != "" {
			msg = tr("没有匹配的应用或窗口")
		}
		a.renderAwayNote(c, msg)
		return
	}
	if a.pageSort("windows", windowSorts()) == "title" {
		byText(wins, func(w *savedWindow) string { return w.Title })
	}
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(20).Gap(14).Children(func() {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				ui.Text(c, fmt.Sprintf(tr("上次开着 · %s"), savedWhen(kept.At))).FontSize(13).FontWeight(600).Grow(1).SingleLine()
				if a.canWake(id) {
					ui.Text(c, tr("点一个，会先唤醒电脑再打开它")).FontSize(12).TextColor(t.TextMuted).SingleLine()
				}
			})
			a.tileGrid(c, len(wins), func(i int) {
				w := wins[i]
				title := firstNonEmpty(w.Title, w.App)
				tile := ui.ButtonBase(c.Key(fmt.Sprintf("away-win-%d", w.ID))).Grow(1).Basis(0).MinWidth(0).
					AlignItems(ui.Stretch).Label(w.App + " " + w.Title).FocusRing(false)
				windowTile(c, tile, w.still(), title, w.App, nil, nil)
				if tile.Clicked() {
					a.wakeFor(d, wakeWish{page: navWindows, window: w.ID})
				}
			})
		})
	})
}
