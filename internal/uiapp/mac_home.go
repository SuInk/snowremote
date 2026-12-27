package uiapp

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"

	"anyremote/internal/protocol"
)

// MARK: - A computer's 主页
//
// Its screen in its own shape, its terminals under it, and the conversation with it down the right side:
// behind a tab, few find that they can talk to a computer. That side is as wide as it is dragged, or
// closed (mac_home_side.go). All of it is on the computer's own desktop
// picture, washed out, so the screen doesn't stand out as a picture glued to a gray page.

const (
	homePad       = 20
	homeGap       = 14
	homeChatMin   = 240
	homePicRadius = 9                      // more would cut into what is in a screen's corners
	homeSwitch    = 220 * time.Millisecond // from one computer's to another's
)

// homeFrame is how a computer's 主页 is laid out.
type homeFrame struct {
	picW, picH float32
	chatW      float32 // width of the right side drawer (0 if hidden or no room)
	room       float32 // the page's height, inside its margins
}

// homeFrameOf fits a screen of that shape beside the collapsible right side drawer.
func (a *App) homeFrameOf(c *ui.Context, aspect float32, below bool) homeFrame {
	_, winH := c.Size()
	wide := a.mainWidth(c) - 2*homePad
	f := homeFrame{room: max(260, winH-pageBarH-2*homePad)}
	if a.mainWidth(c) < barTabsMinW { // the tabs have a row of their own
		f.room = max(260, f.room-42)
	}
	left := wide
	widest := min(homeChatMost, wide-homeGap-previewMinH*aspect)
	if widest >= homeChatMin && f.room >= 340 && !a.settings.HomeChatHidden {
		f.chatW = min(max(wide*0.3, homeChatMin), 340, widest)
		if w := a.settings.HomeChatWidth; w > 0 {
			f.chatW = min(max(w, homeChatMin), widest)
		}
		left = wide - f.chatW - homeGap
	}
	f.picW, f.picH = left, left/aspect
	most := f.room
	if below {
		most = max(previewMinH, f.room-(statsHigh+homeGap))
	}
	if f.picH > most {
		f.picW, f.picH = most*aspect, most
	}
	if f.chatW > 0 && a.settings.HomeChatWidth <= 0 { // what the screen leaves is the side drawer's
		f.chatW = max(f.chatW, min(420, widest, wide-homeGap-f.picW))
	}
	f.picH = max(f.picH, previewMinH)
	return f
}

// renderHome lays a 主页 out: preview + stats on the left, unified Antigravity-style right drawer.
func (a *App) renderHome(c *ui.Context, d sideDevice, f homeFrame, main func()) {
	a.homeChat, a.homeChatW = f.chatW > 0, f.chatW
	ui.Row(c.Key("home-"+homeID(d))).Transition(shownMotion(c, ui.ElementTransition{Duration: homeSwitch, Colors: true, Enter: &ui.Motion{Y: 10}})).Grow(1).Basis(0).MinHeight(0).FillWidth().Padding(homePad, homePad, 0, homePad).Children(func() {
		ui.Scroll(c.Key("home-main")).FillHeight().Grow(1).Basis(0).MinWidth(0).Children(func() {
			ui.Column(c).FillWidth().Gap(homeGap).AlignItems(ui.Center).Padding(0, 0, homePad, 0).Children(main)
		})
		if f.chatW > 0 || a.chatDragging {
			a.renderHomeSideHandle(c, f.chatW)
		}
		if f.chatW > 0 {
			ui.Column(c.Key("home-side")).Width(f.chatW).Shrink(0).FillHeight().Padding(0, 0, homePad, 0).Children(func() {
				a.renderHomeSideDrawer(c, d, f.chatW)
			})
		}
	})
}

// shownMotion is t while the window shows. Behind others nothing moves until it does, and what was
// coming in would stay unseen in the window's picture (Mission Control, a phone looking at this Mac).
func shownMotion(c *ui.Context, t ui.ElementTransition) ui.ElementTransition {
	if c.WindowHidden() {
		t.Duration, t.Animation, t.ExitDuration = -1, nil, 0
	}
	return t
}

// homeChatTo is the conversation with the computer of a 主页, connected or not.
func (a *App) homeChatTo(d sideDevice, w float32) chatTo {
	to := chatTo{panel: w}
	switch {
	case d.kind == devOffline:
		to.id = d.offline.DeviceID
	case a.conn != nil && a.sideConnected(d.pc):
		to.id = a.chatHost()
	default:
		to.id = d.pc.id
		to.reach = func() {
			if a.conn != nil && a.sideConnected(d.pc) || a.connecting && a.desiredEndpoint == d.pc.ep {
				return
			}
			a.wantDesktop = false
			a.page = navDevices
			a.openComputer(d.pc, true)
		}
	}
	to.ids = []string{to.id}
	return to
}

func sideTabMeta(kind sideTabKind) (title, sym string, svg *ui.SVG) {
	switch kind {
	case sideTabStats:
		return tr("性能"), "gauge.with.dots.needle.67percent", svgGauge
	case sideTabTerm:
		return tr("终端"), "apple.terminal", svgTerminal
	case sideTabWindows:
		return tr("窗口"), "macwindow", svgWindow
	case sideTabFiles:
		return tr("文件"), "folder", svgFolder
	case sideTabPorts:
		return tr("端口转发"), "arrow.left.arrow.right", svgArrows
	case sideTabLauncher:
		return tr("新标签页"), "plus.square", svgPlus
	default:
		return tr("会话"), "bubble.left.and.text.bubble.right", svgChat
	}
}

// homeSideWidth returns the right side pane's exact width in the current frame (0 if hidden or no room).
func (a *App) homeSideWidth(c *ui.Context, d sideDevice) float32 {
	if a.settings.HomeChatHidden {
		return 0
	}
	aspect := float32(1.6)
	below := false
	if d.kind == devPC {
		connected := a.sideConnected(d.pc) && a.conn != nil
		aspect = a.remoteScreenAspect(d.pc.ep, connected, nil)
		below = a.showsStats(d)
	}
	return a.homeFrameOf(c, aspect, below).chatW
}

// homeSideFits reports whether the right side drawer fits in the current frame for d.
func (a *App) homeSideFits(c *ui.Context, d sideDevice) bool {
	return a.homeSideWidth(c, d) > 0
}

// renderTopSideHeader renders the Antigravity-style top bar directly aligned over the right side
// pane (width == sideW): left-aligned dynamic multi-tab strip ([ 会话 ] [ 终端 ] [ + ]) and
// right-aligned [ ⤢ ] [ ◨ ] controls.
func (a *App) renderTopSideHeader(c *ui.Context, d sideDevice, connected bool, sideW float32) {
	t := c.Theme()
	a.ensureSideTabs()
	canClose := len(a.homeSideTabs) > 1

	ui.Row(c.Key("home-side-topbar")).Width(sideW).Height(pageBarH).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Row(c.Key("home-side-tabstrip")).Grow(1).Basis(0).MinWidth(0).Gap(3).AlignItems(ui.Center).Clip().Children(func() {
			for _, tb := range a.homeSideTabs {
				tb := tb
				title, sym, ic := sideTabMeta(tb.kind)
				active := tb.id == a.homeSideActive
				tabEl := ui.Row(c.Key(fmt.Sprintf("side-tab-%d", tb.id))).Height(28).Padding(0, 6, 0, 9).Radius(8).Gap(5).
					Shrink(0).AlignItems(ui.Center)
				if active {
					bg := ui.RGB(255, 255, 255)
					if t.Dark {
						bg = ui.RGBA(255, 255, 255, 0.14)
					}
					tabEl.Background(bg)
				} else if tabEl.Hovered() {
					tabEl.Background(t.Text.Alpha(0.06))
				}
				tabEl.Children(func() {
					pick := ui.ButtonBase(c.Key(fmt.Sprintf("side-tab-pick-%d", tb.id))).Height(28).Gap(5).AlignItems(ui.Center).
						Label(tr("侧栏标签 ") + title).FocusRing(false)
					col := t.TextMuted
					weight := 400
					if active {
						col = t.Text
						weight = 600
					}
					pick.Children(func() {
						sf(c, sym, ic, 12).Color(col)
						ui.Text(c, title).FontSize(12).FontWeight(weight).TextColor(col).SingleLine()
					})
					if pick.Clicked() {
						a.homeSideActive = tb.id
					}
					if canClose {
						cls := ui.ButtonBase(c.Key(fmt.Sprintf("side-tab-close-%d", tb.id))).Size(16, 16).Radius(4).Center().
							Label(tr("关闭侧栏标签")).FocusRing(false)
						if cls.Hovered() {
							cls.Background(t.Text.Alpha(0.14))
						}
						cls.Children(func() { sf(c, "xmark", svgClose, 9).Color(t.TextMuted) })
						if cls.Clicked() {
							a.closeSideTab(tb.id)
						}
					}
				})
			}
			if barIcon(c, "home-side-add", "plus", svgPlus, tr("新建右侧标签页"), false).Size(26, 26).Clicked() {
				a.addSideTab(sideTabLauncher)
			}
		})

		// Rightmost sidebar.right toggle button
		b := ui.ButtonBase(c.Key("home-chat-toggle")).Size(30, 30).Radius(8).Shrink(0).Center().
			Label(tr("收起会话")).Tooltip(tr("收起会话") + " " + keyLabel("⇧\\")).Selected(true).FocusRing(false).Background(t.Text.Alpha(0.14))
		b.Children(func() {
			sf(c, "sidebar.right", svgSideRight, 15).Color(t.Text.Alpha(0.85))
			if a.activeSideTabKind() != sideTabChat && connected && a.chatUnread > 0 {
				ui.Box(c).Absolute().Right(4).Top(4).Size(6, 6).Radius(3).Background(t.Danger)
			}
		})
		if b.Clicked() {
			a.showHomeChat(false)
		}
	})
}

// renderHomeSideDrawer renders the Antigravity-style right pane content cleanly without a second
// nested header bar (tabs, +, expand, and sidebar.right toggle all live in the top bar).
func (a *App) renderHomeSideDrawer(c *ui.Context, d sideDevice, w float32) {
	t := c.Theme()
	to := a.homeChatTo(d, w)
	server := d.kind == devPC && d.pc.server
	a.ensureSideTabs()
	curTab := a.activeSideTab()
	if server && curTab.kind == sideTabWindows {
		curTab.kind = sideTabChat
	}
	if curTab.kind == sideTabChat && !a.chatAway(to) {
		a.chatUnread = 0
	}
	borderCol := t.Text.Alpha(0.12)
	ui.Column(c.Key("home-chat")).FillWidth().Grow(1).Basis(0).MinHeight(0).Radius(16).Clip().
		Background(glassFill(t)).Border(0.5, t.Text.Alpha(0.14)).Children(func() {
		switch curTab.kind {
		case sideTabStats:
			a.renderHomeSideStats(c, d, w)
		case sideTabLauncher:
			a.renderHomeSideLauncher(c, d, to, w)
		case sideTabTerm:
			a.renderHomeSideTerminals(c, d, w)
		case sideTabWindows:
			a.renderHomeSideWindows(c, d, w)
		case sideTabFiles:
			a.renderHomeSideFiles(c, d)
		case sideTabPorts:
			a.renderHomeSidePorts(c, d)
		default:
			a.renderPinnedClipboardCard(c, to, borderCol)
			ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(borderCol)
			a.renderChat(c, to)
		}
	})
}

func (a *App) renderHomeSideStats(c *ui.Context, d sideDevice, w float32) {
	t := c.Theme()
	if !a.showsStats(d) {
		msg := tr("它上线后这里显示实时性能")
		if d.kind == devPC && a.conn != nil && a.sideConnected(d.pc) {
			msg = tr("这台电脑暂不支持性能监控")
		}
		ui.Column(c.Key("home-side-stats-away")).Grow(1).Basis(0).FillWidth().Center().Padding(0, 20).Gap(8).Children(func() {
			sf(c, "gauge.with.dots.needle.67percent", svgGauge, 22).Color(t.TextMuted)
			ui.Text(c, msg).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
		})
		return
	}
	ui.Scroll(c.Key("home-side-stats")).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(12, 12, 16, 12).Gap(12).Children(func() {
			a.renderHomeStats(c, max(200, w-24))
		})
	})
}

func (a *App) renderHomeSideFiles(c *ui.Context, d sideDevice) {
	t := c.Theme()
	connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
	if !connected {
		ui.Column(c.Key("home-side-files-away")).Grow(1).Basis(0).FillWidth().Center().Padding(0, 20).Gap(8).Children(func() {
			sf(c, "folder", svgFolder, 22).Color(t.TextMuted)
			ui.Text(c, tr("它上线后才能看它的文件")).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
		})
		return
	}
	ui.Column(c.Key("home-side-files")).Grow(1).Basis(0).FillWidth().MinHeight(0).Children(func() {
		a.renderMacFiles(c)
	})
}

func (a *App) renderHomeSidePorts(c *ui.Context, d sideDevice) {
	t := c.Theme()
	connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
	if !connected {
		ui.Column(c.Key("home-side-ports-away")).Grow(1).Basis(0).FillWidth().Center().Padding(0, 20).Gap(8).Children(func() {
			sf(c, "arrow.left.arrow.right", svgArrows, 22).Color(t.TextMuted)
			ui.Text(c, tr("先连上一台电脑")).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
		})
		return
	}
	ui.Column(c.Key("home-side-ports")).Grow(1).Basis(0).FillWidth().MinHeight(0).Children(func() {
		a.renderMacPorts(c)
	})
}

func (a *App) renderHomeSideLauncher(c *ui.Context, d sideDevice, to chatTo, w float32) {
	t := c.Theme()
	connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
	server := d.kind == devPC && d.pc.server
	terms := a.homeTermTiles(c, d)

	var wins []struct {
		app protocol.AppEntry
		win protocol.WindowInfo
	}
	if connected && !server {
		for _, app := range a.snapshot.Apps {
			if app.Category == protocol.CategoryTerminal {
				continue
			}
			for _, win := range app.Windows {
				wins = append(wins, struct {
					app protocol.AppEntry
					win protocol.WindowInfo
				}{app: app, win: win})
			}
		}
	}

	toolRow := func(key, sym string, svg *ui.SVG, label string, count int, dot bool, onClick func()) {
		b := ui.ButtonBase(c.Key(key)).FillWidth().Height(34).Padding(0, 10).Radius(8).Gap(10).AlignItems(ui.Center).
			Label(label).FocusRing(false)
		if b.Hovered() {
			b.Background(t.Text.Alpha(0.08))
		}
		b.Children(func() {
			sf(c, sym, svg, 14).Color(t.Text.Alpha(0.75))
			ui.Text(c, label).FontSize(13).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
			if dot {
				ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(t.Danger)
			} else if count > 0 {
				ui.Box(c).Height(18).Padding(0, 6).Radius(5).Shrink(0).Center().Background(t.Text.Alpha(0.07)).Children(func() {
					ui.Text(c, fmt.Sprint(count)).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
				})
			}
			sf(c, "chevron.right", svgChevronRight, 9.5).Color(t.TextMuted)
		})
		if b.Clicked() {
			onClick()
		}
	}

	sectionHead := func(title string, count int) {
		ui.Row(c).FillWidth().Padding(10, 10, 2, 10).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).SingleLine()
			if count > 0 {
				ui.Box(c).Height(16).Padding(0, 5).Radius(4).Center().Background(t.Text.Alpha(0.07)).Children(func() {
					ui.Text(c, fmt.Sprint(count)).FontSize(10.5).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
				})
			}
		})
	}

	ui.Scroll(c.Key("home-launcher-scroll")).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(10, 8, 16, 8).Gap(2).Children(func() {
			toolRow("launch-stats", "gauge.with.dots.needle.67percent", svgGauge, tr("性能"), 0, false, func() {
				a.activeSideTab().kind = sideTabStats
			})
			toolRow("launch-chat", "bubble.left.and.text.bubble.right", svgChat, tr("传输与剪贴板"), 0, connected && a.chatUnread > 0, func() {
				a.activeSideTab().kind = sideTabChat
			})
			toolRow("launch-terms", "apple.terminal", svgTerminal, tr("终端"), len(terms), false, func() {
				a.activeSideTab().kind = sideTabTerm
			})
			if !server {
				toolRow("launch-wins", "macwindow", svgWindow, tr("窗口"), len(wins), false, func() {
					a.activeSideTab().kind = sideTabWindows
				})
			}
			toolRow("launch-files", "folder", svgFolder, tr("文件"), 0, false, func() {
				a.activeSideTab().kind = sideTabFiles
			})
			toolRow("launch-ports", "arrow.left.arrow.right", svgArrows, tr("端口转发"), len(a.forwardList()), false, func() {
				a.activeSideTab().kind = sideTabPorts
			})

			if clip, ok := a.latestRemoteClip(to.ids); ok {
				sectionHead(tr("电脑当前剪贴板"), 0)
				b := ui.ButtonBase(c.Key("launch-clip-copy")).FillWidth().Height(32).Padding(0, 10).Radius(8).Gap(8).
					AlignItems(ui.Center).Label(tr("复制")).FocusRing(false)
				if b.Hovered() {
					b.Background(t.Text.Alpha(0.08))
				}
				b.Children(func() {
					sf(c, "doc.on.clipboard", svgClipboard, 12.5).Color(macAccent(t))
					ui.Text(c, clip.text).FontSize(12).Grow(1).MinWidth(0).SingleLine()
					ui.Text(c, tr("复制")).FontSize(11).TextColor(macAccent(t)).Shrink(0)
				})
				if b.Clicked() {
					a.copyChatText(c, clip)
				}
			}

			if len(terms) > 0 {
				sectionHead(tr("活动终端"), len(terms))
				for i, tile := range terms {
					if i >= 4 {
						break
					}
					tile := tile
					b := ui.ButtonBase(c.Key("launch-t-"+tile.key)).FillWidth().Height(30).Padding(0, 10).Radius(8).Gap(8).
						AlignItems(ui.Center).Label(tile.title).FocusRing(false)
					if b.Hovered() {
						b.Background(t.Text.Alpha(0.08))
					}
					b.Children(func() {
						ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(t.Success)
						ui.Text(c, tile.title).FontSize(12).Grow(1).MinWidth(0).SingleLine()
					})
					if b.Clicked() {
						tile.open()
					}
				}
			}

			if len(wins) > 0 {
				sectionHead(tr("常用窗口"), len(wins))
				for i, it := range wins {
					if i >= 4 {
						break
					}
					it := it
					b := ui.ButtonBase(c.Key(fmt.Sprintf("launch-w-%d", it.win.WindowID))).FillWidth().Height(30).Padding(0, 10).Radius(8).Gap(8).
						AlignItems(ui.Center).Label(it.app.Name).FocusRing(false)
					if b.Hovered() {
						b.Background(t.Text.Alpha(0.08))
					}
					b.Children(func() {
						a.renderAppIcon(c, it.app, 15)
						ui.Text(c, it.app.Name).FontSize(12).Grow(1).MinWidth(0).SingleLine()
					})
					if b.Clicked() {
						a.openWindowStream(it.win)
					}
				}
			}
		})
	})
}

func (a *App) renderHomeSideTerminals(c *ui.Context, d sideDevice, w float32) {
	t := c.Theme()
	tiles := a.homeTermTiles(c, d)
	innerW := max(180, w-24)
	ui.Column(c.Key("home-side-terms")).Grow(1).Basis(0).FillWidth().MinHeight(0).Children(func() {
		ui.Scroll(c.Key("home-side-terms-scroll")).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(12, 12).Gap(10).Children(func() {
				if len(tiles) == 0 {
					ui.Column(c).FillWidth().Padding(28, 12).Gap(8).AlignItems(ui.Center).Children(func() {
						sf(c, "apple.terminal", svgTerminal, 22).Color(t.TextMuted)
						ui.Text(c, tr("暂无活动终端")).FontSize(13).FontWeight(500).TextColor(t.TextMuted)
						ui.Text(c, tr("点击下方按钮快速开启远程终端")).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center)
					})
					return
				}
				for _, tile := range tiles {
					renderHomeTile(c, tile, innerW, 68)
				}
			})
		})
		if d.kind == devPC {
			ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(t.Text.Alpha(0.10))
			ui.Row(c).FillWidth().Padding(10, 12).Shrink(0).Children(func() {
				b := homeSectionBtn(c, "side-new-term", tr("新建终端")).FillWidth().Height(32).Center()
				if b.Clicked() {
					a.startNew(d, newTerm)
				}
			})
		}
	})
}

func (a *App) renderHomeSideWindows(c *ui.Context, d sideDevice, w float32) {
	t := c.Theme()
	connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
	type winCard struct {
		app protocol.AppEntry
		win protocol.WindowInfo
	}
	var wins []winCard
	if connected {
		for _, app := range a.snapshot.Apps {
			if app.Category == protocol.CategoryTerminal {
				continue
			}
			for _, win := range app.Windows {
				wins = append(wins, winCard{app: app, win: win})
			}
		}
	}
	ui.Column(c.Key("home-side-wins")).Grow(1).Basis(0).FillWidth().MinHeight(0).Children(func() {
		ui.Scroll(c.Key("home-side-wins-scroll")).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(12, 12).Gap(8).Children(func() {
				if len(wins) == 0 {
					ui.Column(c).FillWidth().Padding(28, 12).Gap(8).AlignItems(ui.Center).Children(func() {
						sf(c, "macwindow", svgWindow, 22).Color(t.TextMuted)
						hint := tr("连上后可在这里直接打开电脑上的应用窗口")
						if connected {
							hint = tr("电脑上当前没有打开的窗口")
						}
						ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center)
					})
					return
				}
				for _, it := range wins {
					sub := cleanWindowTitle(it.win.Title)
					if strings.EqualFold(sub, cleanWindowTitle(it.app.Name)) {
						sub = ""
					}
					edge := t.Text.Alpha(0.10)
					card := ui.ButtonBase(c.Key(fmt.Sprintf("side-win-%d", it.win.WindowID))).FillWidth().Height(48).
						Padding(0, 10).Radius(11).Gap(9).AlignItems(ui.Center).
						Label(it.app.Name).FocusRing(false)
					if card.Hovered() {
						edge = macAccent(t).Alpha(0.5)
					}
					card.Background(glassFill(t)).Border(0.5, edge)
					card.Children(func() {
						ui.Box(c).Size(26, 26).Radius(7).Shrink(0).Center().Background(t.Text.Alpha(0.06)).Children(func() {
							a.renderAppIcon(c, it.app, 18)
						})
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, it.app.Name).FontSize(12.5).FontWeight(500).SingleLine()
							if sub != "" {
								ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).SingleLine()
							}
						})
						sf(c, "chevron.right", svgChevronRight, 10).Color(t.TextMuted)
					})
					if card.Clicked() {
						a.openWindowStream(it.win)
					}
				}
			})
		})
		if d.kind == devPC && a.canNewWindow(d) {
			ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(t.Text.Alpha(0.10))
			ui.Row(c).FillWidth().Padding(10, 12).Shrink(0).Children(func() {
				b := homeSectionBtn(c, "side-new-win", tr("新建窗口")).FillWidth().Height(32).Center()
				if b.Clicked() {
					a.startNew(d, newWindow)
				}
			})
		}
	})
}

func (a *App) renderPinnedClipboardCard(c *ui.Context, to chatTo, borderCol ui.Color) {
	t := c.Theme()
	clip, hasClip := a.latestRemoteClip(to.ids)
	cardBg := ui.RGBA(0, 0, 0, 0.03)
	if t.Dark {
		cardBg = ui.RGBA(255, 255, 255, 0.045)
	}
	ui.Column(c.Key("home-pin-clip")).FillWidth().Padding(10, 12).Shrink(0).Children(func() {
		ui.Column(c).FillWidth().Padding(9, 11).Radius(11).Gap(7).Background(cardBg).Border(0.5, borderCol).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				sf(c, "doc.on.clipboard", svgClipboard, 11.5).Color(macAccent(t))
				ui.Text(c, tr("电脑当前剪贴板")).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted).SingleLine()
				ui.Spacer(c)
				if hasClip {
					ui.Text(c, shortWhen(clip.at)).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
				}
			})
			if hasClip {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, clip.text).FontSize(12.5).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
					accent := macAccent(t)
					cp := ui.ButtonBase(c.Key("home-pin-copy")).Height(24).Padding(0, 9).Radius(6).Shrink(0).Center().
						Label(tr("复制")).FocusRing(false)
					cpBg := accent.Alpha(0.14)
					if cp.Hovered() {
						cpBg = accent.Alpha(0.24)
					}
					cp.Background(cpBg)
					cp.Children(func() {
						ui.Text(c, tr("复制")).FontSize(11.5).FontWeight(500).TextColor(accent).SingleLine()
					})
					if cp.Clicked() {
						a.copyChatText(c, clip)
					}
				})
			} else {
				ui.Text(c, tr("电脑上复制的文字会置顶显示在这里")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
		})
	})
}

// glassFill is a panel's over the computer's washed-out desktop picture.
func glassFill(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.07)
	}
	return ui.RGBA(255, 255, 255, 0.6)
}

// MARK: Terminals under the picture

// homeTile is one of the terminals shown there.
type homeTile struct {
	key, title string
	text       string // what it last showed here
	end        func()
	open       func()
	kill       func() // nil where it can't be ended from here
}

func homeID(d sideDevice) string {
	if d.kind == devOffline {
		return d.offline.DeviceID
	}
	return d.pc.id
}

// homeTermTiles is its terminals, the newest first: those running while it is connected, else those that
// were.
func (a *App) homeTermTiles(c *ui.Context, d sideDevice) []homeTile {
	connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
	id := homeID(d)
	list := a.settings.LastTerminals[id]
	if connected {
		id = firstNonEmpty(a.snapshot.Host.HostID, id)
		list = savedTerminals(a.snapshot.Sessions)
	}
	texts := a.termTextsOf(id)
	var out []homeTile
	for _, s := range slices.Backward(list) {
		tile := homeTile{key: s.ID, title: s.Name, text: texts[s.ID].Text}
		switch {
		case connected:
			tile.open = func() {
				a.openTab(d, navTerminals)
				a.attachRemoteTerm(s.ID, s.Name)
			}
			tile.kill = func() {
				if i := slices.IndexFunc(a.snapshot.Sessions, func(l protocol.TermSessionInfo) bool { return l.SessionID == s.ID }); i >= 0 {
					a.askKillTerm(a.snapshot.Sessions[i])
				}
			}
			for _, t := range a.snapshot.Sessions {
				if t.SessionID != s.ID {
					continue
				}
				if st := a.termShown(t); st != aiNone {
					tile.end = func() { aiBadge(c, st) }
				}
			}
		case d.kind == devOffline: // its text can be read meanwhile
			tile.open = func() {
				a.awayTerm = s.ID
				a.openTab(d, navTerminals)
			}
		default:
			tile.open = func() {
				a.deviceSel, a.page = d.key, navTerminals
				a.openSavedTerm(d.pc, s)
			}
		}
		out = append(out, tile)
	}
	return out
}

func homeSectionBtn(c *ui.Context, key, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, 10).Radius(8).Gap(5).Shrink(0).
		AlignItems(ui.Center).Label(label).FocusRing(false)
	bg := glassFill(t)
	border := t.Text.Alpha(0.12)
	if b.Hovered() {
		bg = t.Text.Alpha(0.13)
		border = t.Text.Alpha(0.24)
	}
	b.Background(bg).Border(0.5, border)
	b.Children(func() {
		sf(c, "plus", svgPlus, 11).Color(t.TextMuted)
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(t.Text.Alpha(0.9)).SingleLine()
	})
	return b
}

// renderHomeTerminalsSection shows active (or last open) terminals in compact 2-column cards, with
// a compact + 新建终端 button in the section header instead of a full-width action bar.
func (a *App) renderHomeTerminalsSection(c *ui.Context, d sideDevice, tiles []homeTile, w float32) {
	t := c.Theme()
	connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
	title := tr("活动终端")
	if !connected {
		title = tr("上次开着的终端")
	}
	ui.Column(c.Key("home-tiles")).Width(w).Gap(10).Padding(2, 0, 0, 0).Children(func() {
		ui.Row(c).FillWidth().Height(28).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(13.5).FontWeight(600).SingleLine()
			if len(tiles) > 0 {
				ui.Box(c).Height(19).Padding(0, 6).Radius(5).Center().Background(t.Text.Alpha(0.07)).Children(func() {
					ui.Text(c, fmt.Sprint(len(tiles))).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
				})
			}
			ui.Spacer(c)
			if len(tiles) > 4 && homeAll(c, "home-all-terms", fmt.Sprintf(tr("全部 %d"), len(tiles))) {
				a.openTab(d, navTerminals)
			}
			if d.kind == devPC && homeSectionBtn(c, "home-new-term", tr("新建终端")).Clicked() {
				a.startNew(d, newTerm)
			}
		})

		if len(tiles) == 0 {
			ui.Row(c).FillWidth().Padding(11, 14).Radius(12).Gap(10).AlignItems(ui.Center).
				Background(glassFill(t)).Border(0.5, t.Text.Alpha(0.10)).Children(func() {
				sf(c, "apple.terminal", svgTerminal, 14).Color(t.TextMuted)
				ui.Text(c, tr("暂无活动终端，点击右上角「新建终端」快速开启")).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
			})
			return
		}

		cols := 2
		if w < 460 {
			cols = 1
		}
		shown := tiles[:min(len(tiles), 4)]
		tileW := (w - float32(cols-1)*homeGap) / float32(cols)
		for i := 0; i < len(shown); i += cols {
			ui.Row(c).FillWidth().Gap(homeGap).AlignItems(ui.Start).Children(func() {
				for j := 0; j < cols; j++ {
					if i+j < len(shown) {
						renderHomeTile(c, shown[i+j], tileW, 74)
					} else {
						ui.Box(c).Width(tileW)
					}
				}
			})
		}
	})
}

// renderHomeWindowsSection shows open windows on the computer as compact 2-column cards, with a
// compact + 新建窗口 button in the section header.
func (a *App) renderHomeWindowsSection(c *ui.Context, d sideDevice, w float32) {
	t := c.Theme()
	connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
	type winCard struct {
		app protocol.AppEntry
		win protocol.WindowInfo
	}
	var wins []winCard
	if connected {
		for _, app := range a.snapshot.Apps {
			if app.Category == protocol.CategoryTerminal {
				continue
			}
			for _, win := range app.Windows {
				wins = append(wins, winCard{app: app, win: win})
			}
		}
	}
	ui.Column(c.Key("home-windows")).Width(w).Gap(10).Padding(2, 0, 0, 0).Children(func() {
		ui.Row(c).FillWidth().Height(28).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("常用窗口")).FontSize(13.5).FontWeight(600).SingleLine()
			if len(wins) > 0 {
				ui.Box(c).Height(19).Padding(0, 6).Radius(5).Center().Background(t.Text.Alpha(0.07)).Children(func() {
					ui.Text(c, fmt.Sprint(len(wins))).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
				})
			}
			ui.Spacer(c)
			if len(wins) > 4 && homeAll(c, "home-all-wins", fmt.Sprintf(tr("全部 %d"), len(wins))) {
				a.openTab(d, navWindows)
			}
			if d.kind == devPC && a.canNewWindow(d) && homeSectionBtn(c, "home-new-window", tr("新建窗口")).Clicked() {
				a.startNew(d, newWindow)
			}
		})

		if len(wins) == 0 {
			hint := tr("点击右上角「新建窗口」快速打开电脑上的应用")
			if !connected {
				hint = tr("连上后可在这里直接打开电脑上的应用窗口")
			}
			ui.Row(c).FillWidth().Padding(11, 14).Radius(12).Gap(10).AlignItems(ui.Center).
				Background(glassFill(t)).Border(0.5, t.Text.Alpha(0.10)).Children(func() {
				sf(c, "macwindow", svgWindow, 14).Color(t.TextMuted)
				ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
			})
			return
		}

		cols := 2
		if w < 460 {
			cols = 1
		}
		shown := wins[:min(len(wins), 4)]
		cardW := (w - float32(cols-1)*homeGap) / float32(cols)
		for i := 0; i < len(shown); i += cols {
			ui.Row(c).FillWidth().Gap(homeGap).AlignItems(ui.Start).Children(func() {
				for j := 0; j < cols; j++ {
					if i+j >= len(shown) {
						ui.Box(c).Width(cardW)
						continue
					}
					it := shown[i+j]
					sub := cleanWindowTitle(it.win.Title)
					if strings.EqualFold(sub, cleanWindowTitle(it.app.Name)) {
						sub = ""
					}
					edge := t.Text.Alpha(0.12)
					card := ui.ButtonBase(c.Key(fmt.Sprintf("home-win-%d", it.win.WindowID))).Width(cardW).Height(50).
						Padding(0, 12).Radius(12).Gap(10).AlignItems(ui.Center).
						Label(it.app.Name).FocusRing(false)
					if card.Hovered() {
						edge = macAccent(t).Alpha(0.5)
					}
					card.Background(glassFill(t)).Border(0.5, edge)
					card.Children(func() {
						ui.Box(c).Size(26, 26).Radius(7).Shrink(0).Center().Background(t.Text.Alpha(0.06)).Children(func() {
							a.renderAppIcon(c, it.app, 18)
						})
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, it.app.Name).FontSize(12.5).FontWeight(500).SingleLine()
							if sub != "" {
								ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).SingleLine()
							}
						})
						ui.Text(c, tr("进入 →")).FontSize(11.5).TextColor(t.TextMuted).Shrink(0).SingleLine()
					})
					if card.Clicked() {
						a.openWindowStream(it.win)
					}
				}
			})
		}
	})
}

// renderHomeTiles keeps compatibility with offline/away home rendering.
func (a *App) renderHomeTiles(c *ui.Context, d sideDevice, tiles []homeTile, w, room float32) {
	if len(tiles) == 0 {
		return
	}
	a.renderHomeTerminalsSection(c, d, tiles, w)
}

// homeAll leads to the page with all of them.
func homeAll(c *ui.Context, key, label string) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(20).Gap(4).Shrink(0).AlignItems(ui.Center).Label(label).FocusRing(false)
	col := t.TextMuted
	if b.Hovered() {
		col = t.Text
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).TextColor(col).FontFeatures("tnum").SingleLine()
		sf(c, "chevron.right", svgChevronRight, 9).Color(col)
	})
	return b.Clicked()
}

func renderHomeTile(c *ui.Context, it homeTile, w, h float32) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("home-term-" + it.key)).Width(w).Shrink(0).Radius(12).Clip().AlignItems(ui.Stretch).Label(tr("终端") + " " + it.title).FocusRing(false)
	edge, shade := t.Text.Alpha(0.12), ui.RGBA(0, 0, 0, 0)
	if b.Hovered() {
		edge, shade = macAccent(t).Alpha(0.5), ui.RGBA(0, 0, 0, 0.24)
	}
	if it.kill != nil {
		b.ContextMenu(func(m *ui.Menu) {
			if m.Item(tr("打开")).Chosen() {
				it.open()
			}
			m.Separator()
			if m.Item(tr("结束终端")).Danger().Chosen() {
				it.kill()
			}
		})
	}
	b.Background(glassFill(t)).Border(0.5, edge).Shadow(0, 6, 18, 0, shade).
		Transition(ui.ElementTransition{Duration: 140 * time.Millisecond, Colors: true, Shadows: true})
	b.AnimatePose(liftPose(b, 2, 0.985), ui.Snappy)
	b.Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			// Compact Card Header Bar
			ui.Row(c).FillWidth().Height(32).Padding(0, 10).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(6.5, 6.5).Radius(3.25).Shrink(0).Background(t.Success)
				ui.Text(c, it.title).FontSize(12).FontWeight(600).TextColor(t.Text).SingleLine().Grow(1).MinWidth(0)
				if it.end != nil {
					it.end()
				}
			})
			ui.Box(c).FillWidth().Height(0.5).Background(t.Text.Alpha(0.08))
			// Compact Dark Terminal Body
			ui.Box(c).FillWidth().Height(h).Background(termBg(t.Dark)).Children(func() {
				if lines := lastLines(it.text, max(1, int((h-14)/14))); len(lines) > 0 {
					ui.Column(c).Fill().Padding(7, 10).Children(func() {
						for _, l := range lines {
							ui.Text(c, l).FontSize(10).Font("monospace").TextColor(termInk(t.Dark).Alpha(0.84)).Height(14).SingleLine()
						}
					})
					return
				}
				ui.Row(c).Fill().Padding(0, 10).Gap(6).AlignItems(ui.Center).Children(func() {
					sf(c, "apple.terminal", svgTerminal, 13).Color(termInk(t.Dark).Alpha(0.45))
					ui.Text(c, tr("运行中 · 点击进入终端")).FontSize(11).Font("monospace").TextColor(termInk(t.Dark).Alpha(0.55)).SingleLine()
				})
			})
		})
	})
	if b.Clicked() {
		it.open()
	}
}

// liftPose is how something to click answers the pointer: it rises under it, and gives as it is pressed.
func liftPose(b ui.Element, up, pressed float32) ui.Pose {
	switch {
	case b.Pressed():
		return ui.Pose{Scale: pressed}
	case b.Hovered():
		return ui.Pose{Y: -up}
	}
	return ui.Pose{}
}

// lastLines is the end of a terminal's text, without the empty lines under it.
func lastLines(text string, n int) []string {
	text = strings.TrimRight(text, " \t\r\n")
	if text == "" || n <= 0 {
		return nil
	}
	lines := strings.Split(text, "\n")
	blank := false
	lines = slices.DeleteFunc(lines, func(l string) bool { // one empty line says as much as ten
		was := blank
		blank = strings.TrimSpace(l) == ""
		return blank && was
	})
	return lines[max(0, len(lines)-n):]
}

// MARK: What is behind it

// ambient is a computer's desktop picture washed out to a few soft colors, one for each theme: text on
// it reads whatever the picture is.
type ambient struct{ dark, light *ui.Bitmap }

// ambientOf is it, nil until it is made.
func (a *App) ambientOf(host string) *ambient {
	if amb, ok := a.ambients[host]; ok || host == "" {
		return amb
	}
	var saved savedWallpaper
	if a.records != nil && a.readRecord(host, recWallpaper, &saved) {
		a.makeAmbient(host, saved.JPEG)
	} else {
		a.setAmbient(host, nil)
	}
	return nil
}

func (a *App) setAmbient(host string, amb *ambient) {
	if a.ambients == nil {
		a.ambients = map[string]*ambient{}
	}
	a.ambients[host] = amb
}

func (a *App) makeAmbient(host string, data []byte) {
	if _, ok := a.ambients[host]; !ok {
		a.setAmbient(host, nil) // being made: once
	}
	go func() {
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			return
		}
		dark, light := washOut(img)
		a.runUI(func() { a.setAmbient(host, &ambient{ui.NewBitmap(dark), ui.NewBitmap(light)}) })
	}()
}

// washOut makes both pictures of an ambient.
func washOut(img image.Image) (dark, light *image.RGBA) {
	const w, h, bigW, bigH = 8, 6, 320, 240
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.BiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
	tint := func(toward color.RGBA, mix func(lum float64) float64) *image.RGBA {
		few := image.NewRGBA(small.Bounds())
		for y := range h {
			for x := range w {
				p := small.RGBAAt(x, y)
				k := mix((0.2126*float64(p.R) + 0.7152*float64(p.G) + 0.0722*float64(p.B)) / 255)
				at := func(from, to uint8) uint8 { return uint8(float64(from)*k + float64(to)*(1-k)) }
				few.SetRGBA(x, y, color.RGBA{at(p.R, toward.R), at(p.G, toward.G), at(p.B, toward.B), 255})
			}
		}
		out := image.NewRGBA(image.Rect(0, 0, bigW, bigH))
		draw.CatmullRom.Scale(out, out.Bounds(), few, few.Bounds(), draw.Src, nil)
		return out
	}
	// The brighter a place, the less of it is left for light text; the darker, the less for dark text.
	dark = tint(color.RGBA{20, 21, 27, 255}, func(lum float64) float64 { return min(0.3, 0.075/max(lum, 0.01)) })
	light = tint(color.RGBA{246, 246, 249, 255}, func(lum float64) float64 { return 0.14 + 0.22*lum })
	return dark, light
}

// renderAmbient puts it behind the main area on a computer's 主页. Its place is always taken: what is
// after it would otherwise be made anew when it comes, and lose the focus.
func (a *App) renderAmbient(c *ui.Context) {
	under := ui.Box(c.Key("home-ambient")).Absolute().Left(0).Right(0).Top(0).Bottom(0).ZIndex(-1)
	if a.mode == modeWindowStream || a.page != navDevices || a.showingAllDevices() {
		return
	}
	d := a.chosenDevice()
	host := ""
	switch d.kind {
	case devPC:
		if host = d.pc.id; a.conn != nil && a.sideConnected(d.pc) {
			host = firstNonEmpty(a.snapshot.Host.HostID, host)
		}
	case devOffline:
		host = d.offline.DeviceID
	}
	amb := a.ambientOf(host)
	if amb == nil {
		return
	}
	bmp := amb.light
	if c.Theme().Dark {
		bmp = amb.dark
	}
	fade := &ui.Motion{}
	under.Children(func() {
		ui.Image(c.Key("home-ambient-"+host), bmp).Absolute().Fill().Fit(ui.FillBox).
			Transition(shownMotion(c, ui.ElementTransition{Duration: 2 * homeSwitch, Colors: true, Enter: fade, Exit: fade}))
	})
}
