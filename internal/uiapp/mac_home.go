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

	"anyremote/internal/platform"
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

// Keep the preview height in sync with the second tab row in renderComputerBar.
func homeTabsBelow(mainW, sideW float32) bool {
	return mainW-homePad-homeGap-sideW-sideMargin < 580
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
		if a.mainWidth(c) >= barTabsMinW && homeTabsBelow(a.mainWidth(c), f.chatW) {
			f.room = max(260, f.room-42)
		}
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

// renderHome lays a 主页 out: preview + stats in the main column (the full-height right side card
// is rendered beside it in renderDesktopShell so its rounded frame reaches the top edge).
func (a *App) renderHome(c *ui.Context, d sideDevice, f homeFrame, main func()) {
	a.homeChat, a.homeChatW = f.chatW > 0, f.chatW
	rightPad := float32(homePad)
	if f.chatW > 0 || a.chatDragging {
		rightPad = 0
	}
	ui.Row(c.Key("home-"+homeID(d))).Transition(shownMotion(c, ui.ElementTransition{Duration: homeSwitch, Colors: true, Enter: &ui.Motion{Y: 10}})).Grow(1).Basis(0).MinHeight(0).FillWidth().Padding(homePad, rightPad, 0, homePad).Children(func() {
		ui.Scroll(c.Key("home-main")).FillHeight().Grow(1).Basis(0).MinWidth(0).Children(func() {
			ui.Column(c).FillWidth().Gap(homeGap).AlignItems(ui.Center).Padding(0, 0, homePad, 0).Children(main)
		})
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
		return tr("连接"), "gauge.with.dots.needle.67percent", svgGauge
	case sideTabTerm:
		return tr("终端"), "apple.terminal", svgTerminal
	case sideTabWindows:
		return tr("窗口"), "macwindow", svgWindow
	case sideTabFiles:
		return tr("文件"), "folder", svgFolder
	case sideTabPorts:
		return tr("端口转发"), "arrow.left.arrow.right", svgArrows
	case sideTabLauncher:
		return tr("新标签页"), "plus", svgPlus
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
		aspect = a.homePreviewAspect(d, connected, nil)
		below = a.showsStats(d)
	}
	return a.homeFrameOf(c, aspect, below).chatW
}

// homeSideFits reports whether the right side drawer fits in the current frame for d.
func (a *App) homeSideFits(c *ui.Context, d sideDevice) bool {
	return a.homeSideWidth(c, d) > 0
}

// homeSideState returns the computer and right side card width when the current desktop view
// displays the full-height right side panel beside 主页.
func (a *App) homeSideState(c *ui.Context) (sideDevice, float32, bool) {
	if a.narrow || a.page == navPreferences || a.showingAllDevices() {
		return sideDevice{}, 0, false
	}
	d := a.chosenDevice()
	if d.kind != devPC && d.kind != devOffline {
		return sideDevice{}, 0, false
	}
	if a.barPage(d) != navDevices {
		return sideDevice{}, 0, false
	}
	w := a.homeSideWidth(c, d)
	return d, w, w > 0 || a.chatDragging
}

// renderTopSideHeader renders the multi-tab header row inside the top of the right floating card,
// aligned with the left sidebar's title row.
func (a *App) renderTopSideHeader(c *ui.Context, d sideDevice, connected bool, h float32) {
	t := c.Theme()
	a.ensureSideTabs()

	ui.Row(c.Key("home-side-topbar")).FillWidth().Height(h).Shrink(0).Padding(0, sideInset, 0, sideInset).Gap(4).AlignItems(ui.Center).DragWindow().Children(func() {
		ui.Row(c.Key("home-side-tabstrip")).Grow(1).Basis(0).MinWidth(0).Gap(4).AlignItems(ui.Center).Clip().Children(func() {
			for _, tb := range a.homeSideTabs {
				tb := tb
				title, sym, ic := sideTabMeta(tb.kind)
				active := tb.id == a.homeSideActive
				canClose := len(a.homeSideTabs) > 1 || tb.kind != sideTabLauncher
				tabEl := ui.Row(c.Key(fmt.Sprintf("side-tab-%d", tb.id))).Height(28).Padding(0, 6, 0, 9).Radius(8).Gap(5).
					Shrink(0).AlignItems(ui.Center)
				if active {
					bg := ui.RGB(255, 255, 255)
					if t.Dark {
						bg = ui.RGBA(255, 255, 255, 0.12)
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
						weight = 500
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

		if a.activeSideTabKind() == sideTabChat {
			if barIcon(c, "home-chat-select", "checklist", svgCheck, tr("多选"), a.chatSelecting).Size(28, 28).Clicked() {
				a.chatSelecting = !a.chatSelecting
				a.chatSelected = nil
			}
		}

		b := ui.ButtonBase(c.Key("home-chat-toggle")).Size(28, 28).Radius(7).Shrink(0).Center().
			Label(tr("收起会话")).Tooltip(tr("收起会话") + " " + keyLabel("⇧\\")).Selected(true).FocusRing(false)
		sideFill(c, b, false)
		b.Children(func() {
			sf(c, "sidebar.right", svgSideRight, 15).Color(t.Text.Alpha(0.75))
			if a.activeSideTabKind() != sideTabChat && connected && a.chatUnread > 0 {
				ui.Box(c).Absolute().Right(4).Top(4).Size(6, 6).Radius(3).Background(t.Danger)
			}
		})
		if b.Clicked() {
			a.showHomeChat(false)
		}
	})
}

// renderHomeSidePanel renders the right side drawer as a full-height floating rounded card.
// On macOS (rightInset == 0) it extends all the way to the top edge, mirroring renderDesktopSidebar.
// On Windows (rightInset > 0) it sits cleanly below the native top-right caption buttons (— □ ×)
// so they never overlap the card's rounded corner or crush the tab bar.
func (a *App) renderHomeSidePanel(c *ui.Context, d sideDevice, w, rightInset float32) {
	bar := c.TitleBar()
	t := c.Theme()
	connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
	border, shadow := ui.RGBA(0, 0, 0, 0.06), ui.RGBA(0, 0, 0, 0.10)
	if t.Dark {
		border, shadow = ui.RGBA(255, 255, 255, 0.07), ui.RGBA(0, 0, 0, 0.35)
	}
	ui.Column(c.Key("home-side")).Width(w + sideMargin).Shrink(0).FillHeight().Children(func() {
		topPad := float32(sideMargin)
		if rightInset > 0 {
			// Leave room for Windows caption buttons (— □ ×) above the floating card.
			ui.Box(c).FillWidth().Height(max(bar.Height, float32(TitleBarHeight))).Shrink(0).DragWindow()
			topPad = 0
		}
		ui.Box(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Padding(topPad, sideMargin, sideMargin, 0).Children(func() {
			ui.Column(c.Key("home-chat")).Fill().Radius(14).Clip().
				Background(sidebarBg(t)).Border(1, border).Shadow(0, 8, 30, 0, shadow).Children(func() {
				hdrH := float32(desktopBarH - sideMargin)
				if rightInset == 0 {
					hdrH = max(hdrH, bar.Height-sideMargin)
				}
				a.renderTopSideHeader(c, d, connected, hdrH)
				ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(t.Text.Alpha(0.08))
				a.renderHomeSideDrawer(c, d, w)
			})
		})
	})
}

// renderHomeSideDrawer renders the active tab body inside the right floating card.
func (a *App) renderHomeSideDrawer(c *ui.Context, d sideDevice, w float32) {
	to := a.homeChatTo(d, w)
	server := d.kind == devPC && d.pc.server
	a.ensureSideTabs()
	curTab := a.activeSideTab()
	if server && curTab.kind == sideTabWindows {
		curTab.kind = sideTabLauncher
	}
	if curTab.kind == sideTabChat && !a.chatAway(to) {
		a.chatUnread = 0
	}
	ui.Column(c.Key("home-chat-body")).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		switch curTab.kind {
		case sideTabStats:
			ui.Scroll(c.Key("home-side-conn-scroll")).Grow(1).Basis(0).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Padding(14, 14, 16, 14).Gap(6).Children(func() {
					a.renderHomeSideConn(c, d)
				})
			})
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
			a.renderChat(c, to)
		}
	})
}

func (a *App) renderHomeSideSessions(c *ui.Context, d sideDevice) {
	t := c.Theme()
	connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
	terms := a.homeTermTiles(c, d)

	ui.Text(c, tr("会话")).FontSize(12).FontWeight(500).TextColor(t.TextMuted).Padding(0, 6, 4, 6).SingleLine()

	sessAI := map[string]aiShown{}
	if connected {
		for _, s := range a.snapshot.Sessions {
			if st := a.shown(termKey(s.SessionID), s.AIStatus); st != aiNone {
				sessAI[s.SessionID] = st
			}
		}
	}

	shown := min(len(terms), 6)
	for i := range shown {
		tile := terms[i]
		b := ui.ButtonBase(c.Key("side-term-"+tile.key)).FillWidth().Height(34).Padding(0, 6).Radius(8).Gap(9).
			AlignItems(ui.Center).Label(tile.title).FocusRing(false)
		if b.Hovered() {
			b.Background(t.Text.Alpha(0.08))
		}
		b.Children(func() {
			sf(c, "apple.terminal", svgTerminal, 13.5).Color(t.Text.Alpha(0.62))
			ui.Text(c, tile.title).FontSize(13).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
			if st, ok := sessAI[tile.key]; ok {
				col := st.color(t)
				ui.Box(c).Height(20).Padding(0, 7).Radius(6).Shrink(0).Center().Background(col.Alpha(0.18)).Children(func() {
					ui.Text(c, st.text()).FontSize(11).FontWeight(600).TextColor(col).SingleLine()
				})
			}
			sf(c, "chevron.right", svgChevronRight, 9.5).Color(t.Text.Alpha(0.38))
		})
		if b.Clicked() && tile.open != nil {
			tile.open()
		}
	}

	if shown > 0 {
		ui.Box(c).FillWidth().Height(0.5).Margin(4, 6).Background(t.Text.Alpha(0.08))
	}

	actionRow := func(key, label string, count int, onClick func()) {
		b := ui.ButtonBase(c.Key(key)).FillWidth().Height(34).Padding(0, 6).Radius(8).Gap(9).
			AlignItems(ui.Center).Label(label).FocusRing(false)
		if b.Hovered() {
			b.Background(t.Text.Alpha(0.08))
		}
		b.Children(func() {
			sf(c, "plus", svgPlus, 13).Color(t.Text.Alpha(0.62))
			ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(t.Text.Alpha(0.9)).Grow(1).MinWidth(0).SingleLine()
			if count > 0 {
				ui.Text(c, fmt.Sprint(count)).FontSize(12).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
			}
		})
		if b.Clicked() {
			onClick()
		}
	}

	actionRow("side-new-term", tr("新建终端"), len(terms), func() {
		a.startNew(d, newTerm)
	})
	if a.canNewWindow(d) {
		actionRow("side-new-win", tr("添加窗口…"), 0, func() {
			a.startNew(d, newWindow)
		})
	}
}

func (a *App) renderHomeSideTools(c *ui.Context, d sideDevice, w float32) {
	t := c.Theme()
	ui.Text(c, tr("工具")).FontSize(12).FontWeight(500).TextColor(t.TextMuted).Padding(0, 6, 4, 6).SingleLine()

	b := ui.ButtonBase(c.Key("side-send-file")).FillWidth().Height(34).Padding(0, 6).Radius(8).Gap(9).
		AlignItems(ui.Center).Label(tr("发送文件")).FocusRing(false)
	if b.Hovered() {
		b.Background(t.Text.Alpha(0.08))
	}
	b.Children(func() {
		sf(c, "square.and.arrow.up", svgUpload, 13.5).Color(t.Text.Alpha(0.68))
		ui.Text(c, tr("发送文件")).FontSize(13).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
		sf(c, "chevron.right", svgChevronRight, 9.5).Color(t.Text.Alpha(0.38))
	})
	if b.Clicked() {
		a.pickAndSendFiles(a.homeChatTo(d, w))
	}
}

func (a *App) renderHomeSideConn(c *ui.Context, d sideDevice) {
	t := c.Theme()
	connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)

	// Quality grade and color from RTT.
	grade, gradeCol := tr("未连接"), t.TextMuted
	if connected {
		switch {
		case a.rttMs <= 40:
			grade, gradeCol = tr("优"), t.Success
		case a.rttMs <= 120:
			grade, gradeCol = tr("良"), t.Warning
		default:
			grade, gradeCol = tr("差"), t.Danger
		}
	}

	ui.Row(c).FillWidth().Padding(0, 6, 4, 6).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, tr("连接")).FontSize(12).FontWeight(500).TextColor(t.TextMuted).SingleLine()
		ui.Spacer(c)
		ui.Box(c).Height(20).Padding(0, 7).Radius(6).Center().Background(gradeCol.Alpha(0.18)).Children(func() {
			ui.Text(c, grade).FontSize(11).FontWeight(600).TextColor(gradeCol).SingleLine()
		})
		if connected {
			const bars = 12
			ui.Row(c).Height(16).AlignItems(ui.End).Gap(2).Children(func() {
				hist := a.rttHistory
				for i := range bars {
					var h float32 = 6
					if len(hist) > 0 {
						idx := len(hist) - bars + i
						if idx < 0 {
							idx = 0
						}
						ms := hist[idx]
						// Lower RTT -> fuller bar height (6..15px) with gentle variation.
						switch {
						case ms <= 15:
							h = 10 + float32((ms+int64(i)*3)%6)
						case ms <= 60:
							h = 8 + float32((ms+int64(i)*2)%5)
						default:
							h = 5 + float32((ms+int64(i))%4)
						}
					} else {
						h = 8 + float32((i*3)%6)
					}
					ui.Box(c).Width(2.5).Height(h).Radius(1.25).Background(gradeCol.Alpha(0.82))
				}
			})
		}
	})

	routeText := tr("未连接")
	rttText := "--"
	if connected {
		routeText = a.computerRouteSummary(d, true)
		if a.rtcConnected && !a.settings.ForceTCP && !strings.Contains(routeText, "P2P") {
			routeText += " P2P"
		}
		if a.rttMs > 0 {
			rttText = fmt.Sprintf("%d ms", a.rttMs)
		} else if len(a.rttHistory) > 0 {
			rttText = "< 1 ms"
		}
	} else if d.kind == devPC && d.pc.via != "" {
		routeText = d.pc.via
	}

	codec := "JPEG"
	if platform.CanDecodeVideo() {
		codec = "H264"
		if platform.CanDecodeHEVC() {
			codec = "HEVC"
		}
	}
	enc := "--"
	if connected {
		enc = tr("端到端 · TLS 1.3")
		if actual := codecText(a.streamStats.Codec); actual != "" {
			codec = actual
		} else if a.snapshot.Host.OS != "" && a.snapshot.Host.OS != "darwin" && platform.CanDecodeVideo() {
			codec = "H264"
		} else if sc := a.conn.StreamCodec(); sc != "" {
			if mapped := codecText(sc); mapped != "" {
				codec = mapped
			} else {
				codec = strings.ToUpper(sc)
			}
		}
	}
	qualityText := a.presetShortLabel() + " · " + codec

	kv := func(label, val string) {
		ui.Row(c).FillWidth().Padding(3, 6).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, label).FontSize(12.5).TextColor(t.TextMuted).SingleLine()
			ui.Spacer(c)
			ui.Text(c, val).FontSize(12.5).FontWeight(500).FontFeatures("tnum").SingleLine()
		})
	}
	kv(tr("路径"), routeText)
	kv(tr("延迟"), rttText)
	kv(tr("画质"), qualityText)
	kv(tr("加密"), enc)
}

func (a *App) renderHomeSideStats(c *ui.Context, d sideDevice, w float32) {
	t := c.Theme()
	if !a.showsStats(d) {
		msg := tr("设备上线后可查看实时性能")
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
			ui.Text(c, tr("设备上线后可浏览文件")).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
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
			ui.Text(c, tr("请先连接电脑")).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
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

	type launchTile struct {
		key   string
		sym   string
		svg   *ui.SVG
		label string
		count int
		dot   bool
		kind  sideTabKind
	}
	tiles := []launchTile{
		{key: "launch-chat", sym: "bubble.left.and.text.bubble.right", svg: svgChat, label: tr("会话"), dot: connected && a.chatUnread > 0, kind: sideTabChat},
		{key: "launch-terms", sym: "apple.terminal", svg: svgTerminal, label: tr("终端"), count: len(terms), kind: sideTabTerm},
		{key: "launch-files", sym: "folder", svg: svgFolder, label: tr("文件"), kind: sideTabFiles},
		{key: "launch-ports", sym: "arrow.left.arrow.right", svg: svgArrows, label: tr("端口转发"), count: len(a.forwardList()), kind: sideTabPorts},
		{key: "launch-conn", sym: "gauge.with.dots.needle.67percent", svg: svgGauge, label: tr("连接"), kind: sideTabStats},
	}
	if !server {
		var winCount int
		if connected {
			for _, app := range a.snapshot.Apps {
				if app.Category != protocol.CategoryTerminal {
					winCount += len(app.Windows)
				}
			}
		}
		tiles = append(tiles, launchTile{key: "launch-wins", sym: "macwindow", svg: svgWindow, label: tr("窗口"), count: winCount, kind: sideTabWindows})
	}

	ui.Scroll(c.Key("home-launcher-scroll")).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(20, 16, 20, 16).Gap(12).Children(func() {
			ui.Text(c, tr("打开")).FontSize(12.5).FontWeight(500).TextColor(t.TextMuted).SingleLine()

			for i := 0; i < len(tiles); i += 2 {
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					for j := i; j < i+2; j++ {
						if j >= len(tiles) {
							ui.Box(c).Grow(1).Basis(0)
							continue
						}
						it := tiles[j]
						b := ui.ButtonBase(c.Key(it.key)).Grow(1).Basis(0).MinWidth(0).Height(78).Radius(12).Padding(13, 14).
							Label(it.label).FocusRing(false).Background(t.Text.Alpha(0.05)).Border(0.5, t.Text.Alpha(0.09))
						if b.Hovered() {
							b.Background(t.Text.Alpha(0.10)).Border(0.5, t.Text.Alpha(0.18))
						}
						b.Children(func() {
							ui.Column(c).Fill().Justify(ui.SpaceBetween).Children(func() {
								ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
									sf(c, it.sym, it.svg, 15).Color(t.Text.Alpha(0.82))
									ui.Spacer(c)
									if it.dot {
										ui.Box(c).Size(6, 6).Radius(3).Background(t.Danger)
									} else if it.count > 0 {
										ui.Text(c, fmt.Sprint(it.count)).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
									}
								})
								ui.Text(c, it.label).FontSize(13).FontWeight(500).TextColor(t.Text.Alpha(0.92)).SingleLine()
							})
						})
						if b.Clicked() {
							a.activeSideTab().kind = it.kind
						}
					}
				})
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
		title = tr("上次打开的终端")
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
