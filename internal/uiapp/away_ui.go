package uiapp

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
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
		a.pendingToast = tr("设备当前离线且不支持远程唤醒，请待设备上线后重试。")
		return
	}
	w.host = id
	a.wakeWant = w
	a.wakeComputer(id, d.name)
}

// savedWhen is how old something kept is: 2 小时前.
func savedWhen(at time.Time) string { return firstNonEmpty(offlineAgoText(at.Unix()), tr("刚刚")) }

// renderOfflineHome is the 主页 of a computer that is away: its last picture, the terminals it had
// open.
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
	terms := a.homeTermTiles(c, d)
	f := a.homeFrameOf(c, aspect, len(terms) > 0)
	w, h := f.picW, f.picH
	stage := func() {
		ui.Box(c).Size(w, h).Radius(homePicRadius).Clip().Background(ui.Hex("#141416")).Border(0.5, t.Text.Alpha(0.16)).Children(func() {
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
				ui.Text(c, tr("设备当前离线，可能已睡眠、关机或未运行 SnowRemote")).FontSize(13.5).FontWeight(500).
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
					ui.Text(c, tr("已发送唤醒指令，设备上线后将自动连接（关机启动约需 1–2 分钟）。")).FontSize(12).
						TextColor(ui.RGBA(255, 255, 255, 0.75)).TextAlign(ui.Center)
				}
			})
		})
	}
	a.renderHome(c, d, f, func() {
		stage()
		a.renderHomeTiles(c, d, terms, w, f.room-h-homeGap)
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
		msg := tr("设备上线后可浏览文件")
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
	id := d.offline.DeviceID
	texts := a.termTextsOf(id)
	list := a.settings.LastTerminals[id]
	if len(list) == 0 {
		a.renderAwayNote(c, tr("上次断开时没有活动终端"))
		return
	}
	cur := list[len(list)-1]
	if i := slices.IndexFunc(list, func(s SavedTerminal) bool { return s.ID == a.awayTerm }); i >= 0 {
		cur = list[i]
	}
	text := texts[cur.ID]
	wakes := a.canWake(id)
	room := a.termTabRoom(c)
	if wakes {
		room -= 110
	}
	renderTermCard(c, func() {
		ui.Row(c.Key("term-tabs")).Role(ui.RoleTabList).Label(tr("终端")).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
			for _, s := range list {
				cwd, on := texts[s.ID].Cwd, s.ID == cur.ID
				name := termTabName(protocol.TermSessionInfo{Title: s.Name, Cwd: cwd})
				termTab(c, "away-term-"+s.ID, on, room/float32(len(list))).Children(func() {
					if termTabButton(c, name, s.Name, shortHomePath(cwd), on, func() {
						sf(c, "apple.terminal", svgTerminal, 13).Color(t.Text.Alpha(map[bool]float32{true: 0.8, false: 0.5}[on]))
					}, nil).Clicked() {
						a.awayTerm = s.ID
					}
				})
			}
		})
		if wakes {
			label := tr("唤醒并恢复会话")
			if a.isWaking(id) {
				label = tr("正在唤醒…")
			}
			if barButton(c, "away-term-go", "", nil, label, "blue").Clicked() {
				a.wakeFor(d, wakeWish{page: navTerminals, term: &cur})
			}
		}
	}, func() {
		if text.Text == "" {
			a.renderAwayNote(c, tr("此终端未在这台 Mac 上打开过，暂无本地缓存记录"))
			return
		}
		if a.awayScrollOf != id+cur.ID { // from its end, as it was left
			a.awayScrollOf = id + cur.ID
			a.awayScroll = ui.ScrollState{Y: 1e9}
		}
		ui.Scroll(c.Key("away-text-" + cur.ID)).Grow(1).Basis(0).FillWidth().TrackScroll(&a.awayScroll).Children(func() {
			ui.Text(c, text.Text).FontSize(13).LineHeight(1.45).Font("monospace").TextColor(termInk(t.Dark).Alpha(0.85)).
				Padding(14, 18).Selectable()
		})
	}, shortHomePath(text.Cwd), func() {
		if text.Text != "" {
			termFootText(c, fmt.Sprintf(tr("%s的终端记录（只读）"), savedWhen(text.At)))
		}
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
		msg := tr("上次断开时没有打开的窗口")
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
				ui.Text(c, fmt.Sprintf(tr("上次打开 · %s"), savedWhen(kept.At))).FontSize(13).FontWeight(600).Grow(1).SingleLine()
				if a.canWake(id) {
					ui.Text(c, tr("点击窗口将先唤醒电脑，上线后自动打开")).FontSize(12).TextColor(t.TextMuted).SingleLine()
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
