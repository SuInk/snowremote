package uiapp

import (
	"fmt"
	"net/url"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"anyremote/internal/protocol"

	"github.com/egoist/mygo/ui"
)

// MARK: - Desktop layout
//
// The sidebar is drawn in mac_sidebar.go. The main area has the page's name on the left of its bar
// and what can be done to it on the right.

// onAllDevices is whether the main area shows 全部设备: chosen, or no computer is open.
func (a *App) onAllDevices() bool {
	if a.page == navDevices {
		return true
	}
	return a.onComputerPage() && a.conn == nil && !a.reconnecting && !a.connecting
}

// computerBadge is a computer's small tile: a white symbol on blue, gray while it can't be reached.
func computerBadge(c *ui.Context, server, reachable bool, size float32) {
	t := c.Theme()
	bg := macAccent(t)
	if !reachable {
		bg = t.Text.Alpha(0.28)
	}
	sym, ic := "laptopcomputer", svgLaptop
	if server {
		sym, ic = "terminal", svgTerminal
	}
	ui.Box(c).Size(size, size).Radius(size * 0.26).Shrink(0).Center().Background(bg).Children(func() {
		sf(c, sym, ic, size*0.6).Color(ui.RGB(255, 255, 255))
	})
}

// computerStatus says how a computer is now, and in what color.
func (a *App) computerStatus(c *ui.Context, sc sideComputer, reachable bool) (string, ui.Color) {
	t := c.Theme()
	failed := a.failureAt(sc.ep)
	switch {
	case a.connecting && sc.ep != "" && a.desiredEndpoint == sc.ep:
		return tr("正在连接…"), t.TextMuted
	case a.sideConnected(sc):
		return tr("已连接"), t.Success
	case failed != "":
		return failed, t.Danger
	case !reachable:
		return tr("离线"), t.TextMuted
	case sc.via == "":
		return tr("在线"), t.TextMuted
	}
	return tr("在线 · ") + sc.via, t.TextMuted
}

// openComputer connects to a computer, or shows it when it is the connected one.
func (a *App) openComputer(sc sideComputer, reachable bool) {
	switch {
	case a.sideConnected(sc):
		if !a.onComputerPage() {
			a.page = navWindows
		}
		a.leaveStreamIfOpen()
	case reachable && !(a.connecting && a.desiredEndpoint == sc.ep):
		a.selectedHostID = sc.ep
		a.endpointInput = sc.ep
		a.connectToEndpoint(sc.ep, "")
		if a.page != navTerminals {
			a.page = navWindows
		}
		a.leaveStreamIfOpen()
	}
}

// renderMacTopBar is the strip level with the traffic lights: the page's name, with the computer and
// how it is reached under it on a computer's page; the page's actions on the right. With the sidebar
// hidden, the computer capsule switches computers from here.
func (a *App) renderMacTopBar(c *ui.Context, rightInset float32) {
	t := c.Theme()
	onComputer := a.onComputerPage()
	connected := a.conn != nil && onComputer
	ui.Box(c).FillWidth().Height(desktopBarH).Shrink(0).DragWindow().Children(func() {
		ui.Row(c).FillWidth().FillHeight().Padding(0, rightInset+12, 0, 20).Gap(10).AlignItems(ui.Center).Children(func() {
			if a.sideHidden {
				a.renderHiddenSideControls(c)
			}
			title := func(s, sub string) {
				ui.Column(c).Shrink(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, s).FontSize(15).FontWeight(600).SingleLine()
					if sub != "" {
						ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
					}
				})
			}
			pageName := map[navPage]string{navWindows: tr("窗口"), navTerminals: tr("终端"), navChat: tr("聊天"), navPorts: tr("端口转发")}
			// The capsule names the computer while the sidebar is hidden; the subtitle needn't again.
			who := a.hostDisplayName() + " · "
			if a.sideHidden {
				who = ""
			}
			switch {
			case connected:
				title(pageName[a.page], who+a.connectedRoute())
			case a.reconnecting && onComputer:
				title(pageName[a.page], who+tr("正在重新连接…"))
			case a.page == navSSH:
				a.renderSSHTopBar(c)
			case onComputer && a.connecting:
				title(a.connectingName(), tr("正在连接…"))
			case a.page == navHostSharing:
				title(tr("帮别人远程协助"), "")
			case a.page == navPreferences || a.page == navAccount:
				title(tr("设置"), "")
			case a.page == navGateway:
				title(tr("网关"), "")
			default:
				title(tr("我的设备"), "")
			}
			ui.Spacer(c)
			switch {
			case connected && a.page == navWindows:
				ui.SearchField(c.Key("top-search"), &a.searchQuery).Placeholder(tr("搜索窗口")).Width(200).Height(28).Shrink(1)
				toolbarGroup(c, func() {
					if toolbarGroupButton(c, "top-send", "square.and.arrow.up", svgUpload, tr("发送文件到电脑")).Clicked() {
						a.pickAndSendFiles()
					}
					if toolbarGroupButton(c, "top-ref", "arrow.clockwise", svgRefresh, tr("刷新")+" ⌘R").Clicked() {
						_ = a.conn.RefreshState()
					}
				})
			case connected && a.page == navTerminals:
				ui.PopoverMenuButton(c.Key("top-newterm"), tr("新建终端"), func(m *ui.Menu) {
					if m.Item(tr("系统默认 Shell")).Chosen() {
						a.createAndOpenTerm("shell", tr("终端"))
					}
					for _, app := range a.snapshot.Apps {
						if !app.InstalledCLI || app.Category == protocol.CategoryTerminal {
							continue
						}
						app := app
						if m.Item(app.Name + " CLI").Chosen() {
							a.createAndOpenTerm(app.ID, app.Name)
						}
					}
				})
			case connected && a.page == navChat:
				a.renderChatToolbar(c)
			case a.page == navGateway && a.settings.RelayURL != "":
				if toolbarIconButton(c.Key("gw-ref"), "arrow.clockwise", svgRefresh, tr("刷新"), a.gatewayLoading).Clicked() {
					a.refreshGateway()
				}
			}
		})
	})
}

// toolbarGroup is a run of toolbar buttons on one soft capsule, as macOS groups related actions.
func toolbarGroup(c *ui.Context, buttons func()) {
	t := c.Theme()
	ui.Row(c).Height(28).Radius(8).Shrink(0).Clip().Background(t.Text.Alpha(0.07)).Children(buttons)
}

// toolbarGroupButton is one button of a toolbarGroup.
func toolbarGroupButton(c *ui.Context, key, symbol string, fallback *ui.SVG, tip string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Size(36, 28).Shrink(0).Center().Label(tip).Tooltip(tip).FocusRing(false)
	if b.Hovered() {
		b.Background(t.Text.Alpha(0.06))
	}
	b.Children(func() { sf(c, symbol, fallback, 15).Color(t.Text.Alpha(0.8)) })
	return b
}

// statusPill is a small dark capsule with a colored dot: 已连接, 在线.
func statusPill(c *ui.Context, text string, dot ui.Color) {
	t := c.Theme()
	bg, fg := ui.Hex("#1d1d1f"), ui.RGB(255, 255, 255)
	if t.Dark {
		bg, fg = ui.RGBA(255, 255, 255, 0.12), t.Text
	}
	ui.Row(c).Height(22).Padding(0, 9, 0, 8).Gap(5).Radius(11).Shrink(0).AlignItems(ui.Center).Background(bg).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dot)
		ui.Text(c, text).FontSize(11.5).FontWeight(600).TextColor(fg).SingleLine()
	})
}

// macPage is a page's scrolling column, centered and as wide as a page reads well.
func macPage(c *ui.Context, body func()) {
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(12, 28, 32, 28).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(640).Gap(22).Children(body)
		})
	})
}

// foldHeader is a page section's heading, "∨ 电脑 5", that folds the section away.
func (a *App) foldHeader(c *ui.Context, key, title string, n int, trailing func()) bool {
	t := c.Theme()
	folded := a.sideFolded[key]
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c.Key("fold-"+key)).Padding(2, 2).Gap(6).AlignItems(ui.Center).Label(title).FocusRing(false)
		b.Children(func() {
			chev, ic := "chevron.down", svgChevronDown
			if folded {
				chev, ic = "chevron.right", svgChevronRight
			}
			sf(c, chev, ic, 10).Color(t.TextMuted)
			ui.Text(c, title).FontSize(13).FontWeight(600)
			ui.Text(c, fmt.Sprint(n)).FontSize(12.5).TextColor(t.TextMuted)
		})
		if b.Clicked() {
			a.toggleFold(key)
		}
		ui.Spacer(c)
		if trailing != nil {
			trailing()
		}
	})
	return !folded
}

// renderMacAllDevices is 我的设备: this computer, the others on the account or nearby, and the phones,
// in one list, as UU 远程 has it. A click on a computer connects to it. 帮别人远程协助 is the way to
// someone else's computer.
func (a *App) renderMacAllDevices(c *ui.Context) {
	t := c.Theme()
	online, offline := a.sidebarComputers()
	macPage(c, func() {
		if a.failedMsg != "" && a.conn == nil && !a.connecting {
			ui.Row(c).FillWidth().Padding(10, 14).Gap(10).Radius(10).AlignItems(ui.Center).Background(t.Danger.Alpha(0.1)).Children(func() {
				ui.Text(c, a.failedMsg).FontSize(12.5).TextColor(t.Danger).Grow(1).MinWidth(0)
			})
		}
		if !a.signedIn() {
			a.loadProviders() // so the sign-in opens with its buttons
			ui.Row(c).FillWidth().Padding(12, 14).Gap(12).Radius(10).AlignItems(ui.Center).Background(macAccent(t).Alpha(0.1)).Children(func() {
				sf(c, "info.circle.fill", svgShield, 16).Color(macAccent(t))
				ui.Text(c, tr("登录后，你的其他电脑会出现在这里")).FontSize(13).FontWeight(500).Grow(1).MinWidth(0)
				if macButton(c.Key("all-signin"), tr("登录…"), false).Clicked() {
					a.openSignIn()
				}
			})
		}

		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("all-assist"), tr("帮别人远程协助"), false).Clicked() {
					a.page = navHostSharing
				}
			})
			card := func(key string, body func(hovered bool), click func()) {
				if click == nil {
					ui.Row(c.Key(key)).FillWidth().MinHeight(52).Padding(8, 14).Gap(12).Radius(10).
						AlignItems(ui.Center).Background(macGroupFill(t)).Children(func() { body(false) })
					return
				}
				b := ui.ButtonBase(c.Key(key)).FillWidth().MinHeight(52).Padding(8, 14).Gap(12).Radius(10).
					AlignItems(ui.Center).FocusRing(false)
				bg := macGroupFill(t)
				if b.Hovered() {
					bg = t.Text.Alpha(0.075)
				}
				b.Background(bg)
				b.Children(func() { body(b.Hovered()) })
				if b.Clicked() {
					click()
				}
			}
			text := func(name, sub string, col ui.Color, self bool) {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, name).FontSize(13.5).FontWeight(500).SingleLine().Shrink(1).MinWidth(0)
						if self {
							ui.Box(c).Padding(1, 5).Radius(4).Background(macAccent(t).Alpha(0.14)).Children(func() {
								ui.Text(c, tr("本机")).FontSize(10.5).FontWeight(600).TextColor(macAccent(t))
							})
						}
					})
					ui.Text(c, sub).FontSize(11.5).TextColor(col).SingleLine()
				})
			}

			// This computer: whether the account's devices can come in.
			card("all-self", func(bool) {
				computerBadge(c, false, a.localHost != nil, 30)
				sub, col := a.selfStatus(c)
				text(hostDisplayName(), sub, col, true)
			}, nil)

			row := func(sc sideComputer, reachable bool) {
				// Keyed by the computer, not its address: a row whose key changed between the press
				// and the release lost the click.
				key := sc.id
				if key == "" {
					key = sc.ep
				}
				card("all-pc-"+key, func(hovered bool) {
					computerBadge(c, sc.server, reachable, 30)
					status, col := a.computerStatus(c, sc, reachable)
					text(sc.name, status, col, false)
					switch {
					case a.connecting && a.desiredEndpoint == sc.ep:
						ui.Spinner(c).Size(14, 14)
					case a.sideConnected(sc) || (reachable && hovered):
						label := tr("连接")
						if a.sideConnected(sc) {
							label = tr("打开")
						}
						ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(macAccent(t))
						sf(c, "arrow.right", svgChevronRight, 11).Color(macAccent(t))
					}
				}, func() { a.openComputer(sc, reachable) })
			}
			// Signed in, the account's computers are on their way: one quiet row holds their place
			// rather than the list growing from nothing.
			if a.signedIn() && a.acctFetchedAt.IsZero() && len(online)+len(offline) == 0 {
				card("all-loading", func(bool) {
					ui.Box(c).Size(30, 30).Shrink(0).Center().Children(func() { ui.Spinner(c).Size(14, 14) })
					ui.Text(c, tr("正在读取账号下的电脑…")).FontSize(12.5).TextColor(t.TextMuted)
				}, nil)
			}
			for _, sc := range online {
				row(sc, true)
			}
			for _, sc := range offline {
				row(sc, false)
			}

			for _, p := range a.myPhones() {
				p := p
				card("all-ph-"+p.id, func(bool) {
					ui.Box(c).Size(30, 30).Shrink(0).Center().Children(func() {
						sf(c, "iphone", svgPhone, 20).Color(t.Text.Alpha(0.75))
					})
					text(p.name, p.status, p.col(t), false)
				}, nil)
			}
		})
	})
}

// selfStatus is this computer's line in 我的设备.
func (a *App) selfStatus(c *ui.Context) (string, ui.Color) {
	t := c.Theme()
	switch {
	case a.localHost == nil && a.localHostErr != "":
		return a.localHostErr, t.Danger
	case a.localHost == nil:
		return tr("正在启动…"), t.TextMuted
	case len(a.hostPermsMissing()) > 0:
		return tr("需要授权，其他设备才能看到和操作这台电脑"), t.Danger
	case a.settings.AccountControlOff && !a.settings.PairingOn:
		return tr("不接受连接（设置 › 安全）"), t.TextMuted
	case !a.signedIn() && !a.settings.PairingOn:
		return tr("登录后，同账号的设备可以控制这台电脑"), t.TextMuted
	}
	if n := len(a.localHost.ActiveClients()); n > 0 {
		return fmt.Sprintf(tr("%d 台设备正在连接"), n), t.Success
	}
	return tr("其他设备可以连接"), t.Success
}

// myPhone is a phone in 我的设备: on the account, connected here, or paired with the code.
type myPhone struct {
	id, name, status string
	on               bool
}

func (p myPhone) col(t *ui.Theme) ui.Color {
	if p.on {
		return t.Success
	}
	return t.TextMuted
}

// myPhones are the account's phones, then the others connected or paired here; connected first.
func (a *App) myPhones() []myPhone {
	active := map[string]bool{}
	if a.localHost != nil {
		for _, cl := range a.localHost.ActiveClients() {
			active[cl.DeviceID] = true
		}
	}
	// One row a device: the computers listed above aren't again here (a Mac that paired with this
	// one as a client), and one name is one row (a phone paired again after a reinstall has a new ID).
	norm := func(n string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(n), ".local")) }
	seen, seenName := map[string]bool{}, map[string]bool{norm(hostDisplayName()): true}
	online, offline := a.sidebarComputers()
	for _, sc := range append(online, offline...) {
		seen[sc.id] = true
		seenName[norm(sc.name)] = true
	}
	var out []myPhone
	add := func(id, name, idle string) {
		if seen[id] || (name != "" && seenName[norm(name)]) {
			return
		}
		seen[id] = true
		if name != "" {
			seenName[norm(name)] = true
		}
		if name == "" {
			name = tr("未命名设备")
		}
		p := myPhone{id: id, name: name, status: idle}
		if active[id] {
			p.status, p.on = tr("正在控制这台电脑"), true
		}
		out = append(out, p)
	}
	for _, d := range a.accountDevices() {
		if d.IsSelf || d.isComputer() {
			continue
		}
		idle := tr("同一账号")
		if d.LastSeen > 0 {
			idle = tr("同一账号") + " · " + formatRelativeTime(d.LastSeen)
		}
		add(d.DeviceID, d.DeviceName, idle)
	}
	if a.localHost != nil {
		for _, cl := range a.localHost.ActiveClients() {
			add(cl.DeviceID, cl.DeviceName, "")
		}
		peers := a.localHost.TrustedPeers()
		sort.SliceStable(peers, func(i, j int) bool { return peers[i].PairedAt > peers[j].PairedAt }) // the latest pairing speaks for the name
		for _, p := range peers {
			add(p.DeviceID, p.DeviceName, tr("配对于 ")+time.Unix(p.PairedAt, 0).Format("2006-01-02"))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].on && !out[j].on })
	return out
}

// hostDisplayName is this computer's name as others see it.
func hostDisplayName() string {
	if n, err := os.Hostname(); err == nil && n != "" {
		return strings.TrimSuffix(n, ".local")
	}
	if runtime.GOOS == "darwin" {
		return tr("这台 Mac")
	}
	return tr("这台电脑")
}

// connectQuiet is how long a connection may take before the page says it is connecting: most are
// quicker, and a wait page flashed for a moment reads as flicker.
const connectQuiet = 400 * time.Millisecond

// connectingName names the computer being connected to: its name where the app knows it, else the
// address's host (never a whole relay URL).
func (a *App) connectingName() string {
	if n := a.pinPromptHost; n != "" {
		return n
	}
	ep := a.desiredEndpoint
	online, offline := a.sidebarComputers()
	for _, sc := range append(online, offline...) {
		if sc.ep != "" && sc.ep == ep {
			return sc.name
		}
	}
	if u, err := url.Parse(ep); err == nil && u.Host != "" {
		return u.Hostname()
	}
	return relayDisplayHost(ep)
}

// renderMacConnecting is the main area while a computer is being connected to: the device list for a
// moment, then the computer's name and a spinner.
func (a *App) renderMacConnecting(c *ui.Context) {
	t := c.Theme()
	if time.Since(a.connectingSince) < connectQuiet {
		// The list stays a moment, its row spinning: a quick connection goes straight to the computer.
		a.renderMacAllDevices(c)
		return
	}
	ui.Column(c).Grow(1).Basis(0).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Padding(0, 40, 64, 40).Gap(10).Children(func() {
		ui.Spinner(c).Size(18, 18)
		ui.Box(c).Height(2)
		ui.Text(c, fmt.Sprintf(tr("正在连接 %s"), a.connectingName())).FontSize(14).FontWeight(500).SingleLine()
		ui.Text(c, tr("第一次连接可能要几秒")).FontSize(12).TextColor(t.TextMuted)
		ui.Box(c).Height(4)
		if macButton(c.Key("conn-cancel"), tr("取消"), false).Clicked() {
			a.disconnectRemote()
			a.page = navDevices
		}
	})
}

// renderMacPairBody is the 本机 card's body: the QR code, and the pairing code to type instead.
func (a *App) renderMacPairBody(c *ui.Context) {
	t := c.Theme()
	link, ok := a.localPairingLink()
	code := a.localHost.PIN()
	exp := a.localHost.PINExpiresAt()
	ui.Row(c).FillWidth().Padding(16, 16, 16, 16).Gap(20).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(116, 116).Shrink(0).Padding(8).Radius(10).Background(ui.RGB(255, 255, 255)).Center().Children(func() {
			if !ok {
				ui.Text(c, tr("没有可用的网络地址")).FontSize(11.5).TextColor(ui.RGB(90, 90, 98))
			} else if bmp := a.pairingQRBitmap(link.URL()); bmp != nil {
				ui.Image(c, bmp).Fit(ui.Contain).Fill().Label(tr("配对二维码"))
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(12).Children(func() {
			ui.Row(c).FillWidth().Gap(24).Children(func() {
				ui.Column(c).Gap(4).Shrink(0).Children(func() {
					ui.Text(c, tr("配对码")).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, code).Font("monospace").FontSize(24).FontWeight(600).LetterSpacing(1.5).Selectable()
					if !exp.IsZero() {
						ui.Textf(c, tr("%s 后自动换新"), formatCountdown(time.Until(exp))).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum")
					} else {
						ui.Text(c, tr("固定配对码")).FontSize(11).TextColor(t.TextMuted)
					}
				})
				ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, tr("本机地址")).FontSize(12).TextColor(t.TextMuted)
					addr := tr("无")
					if len(link.LAN) > 0 {
						addr = link.LAN[0]
					}
					ui.Text(c, addr).Font("monospace").FontSize(14).SingleLine().TruncateMiddle().Selectable()
				})
			})
			ui.Text(c, tr("在手机上打开 AnyRemote，点「添加电脑」扫左边的二维码，或输入配对码。")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				if macButton(c.Key("host-cp"), tr("复制配对码"), true).Clicked() {
					c.WriteClipboard(code)
					c.Toast(tr("已复制配对码"))
				}
				if macButton(c.Key("host-rot"), tr("换一个"), false).Clicked() {
					a.localHost.RotatePIN()
				}
			})
		})
	})
}

// shrunkWindowCount is how many of the computer's windows are still at a phone's size.
func (a *App) shrunkWindowCount() int {
	n := 0
	for _, app := range a.snapshot.Apps {
		for _, w := range app.Windows {
			if w.BundleID == "dev.anyremote.app" || strings.EqualFold(w.AppName, "AnyRemote") {
				continue
			}
			if w.OriginalBounds != nil || (w.Bounds.Width >= 460 && w.Bounds.Width <= 540 && w.Bounds.Height >= 760 && w.Bounds.Height <= 880) {
				n++
			}
		}
	}
	return max(n, a.snapshot.Host.ResizedWindows)
}

// renderMacRestoreBanner is the orange note above the windows when some are still at a phone's
// size from 竖屏重排, with the button that puts them back.
func (a *App) renderMacRestoreBanner(c *ui.Context) {
	t := c.Theme()
	orange := ui.Hex("#FF9F0A")
	text := ui.Hex("#B25E00")
	if t.Dark {
		text = ui.Hex("#FFD9A0")
	}
	msg := tr("有窗口还停在手机尺寸，是上次在手机上「竖屏重排」留下的。")
	if n := a.shrunkWindowCount(); n > 0 {
		msg = fmt.Sprintf(tr("有 %d 个窗口还停在手机尺寸，是上次在手机上「竖屏重排」留下的。"), n)
	}
	ui.Row(c.Key("winhome-restore-all")).FillWidth().Padding(9, 12).Gap(10).Radius(10).AlignItems(ui.Center).
		Background(orange.Alpha(0.12)).Border(1, orange.Alpha(0.25)).Children(func() {
		sf(c, "rectangle.on.rectangle", svgWindow, 15).Color(orange)
		ui.Text(c, msg).FontSize(13).TextColor(text).Grow(1).MinWidth(0)
		b := ui.ButtonBase(c.Key("btn-restore-all-wins")).Height(24).Padding(0, 12).Radius(6).Shrink(0).Center().Label(tr("还原尺寸")).FocusRing(false)
		b.Background(t.Text.Alpha(map[bool]float32{true: 0.16, false: 0.1}[b.Hovered()]))
		b.Children(func() { ui.Text(c, tr("还原尺寸")).FontSize(12) })
		if b.Clicked() {
			a.RestoreAllRemoteWindows()
			c.Toast(tr("已还原全部电脑窗口尺寸"))
		}
	})
}
