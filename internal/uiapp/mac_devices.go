package uiapp

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/sshconn"
)

// MARK: - Devices, as Xcode's Devices window lists them
//
// The sidebar is a searchable list of every device: this Mac, the computers found nearby or on the
// tailnet, and the phones. A row is a round tile, the name and how it is now; the
// chosen row is filled with the accent. The connected computer's places (窗口, 终端, 聊天, 端口转发)
// and its AI apps hang under its row. The main area shows the chosen device large, with its name,
// how it is, and the one thing to do with it: 查看屏幕, 打开终端 or 连接.

type deviceKind int

const (
	devSelf deviceKind = iota
	devPC
	devSSH
	devPhone
)

// sideDevice is one row of the device list.
type sideDevice struct {
	key   string
	kind  deviceKind
	name  string
	pc    sideComputer
	ssh   sshconn.Host
	phone myPhone
}

func pcKey(sc sideComputer) string {
	if sc.id != "" {
		return "pc:" + sc.id
	}
	return "pc:" + sc.ep
}

// desktopDevices is every device that can be controlled from here, in order: this Mac, the computers.
func (a *App) desktopDevices() []sideDevice {
	out := []sideDevice{{key: "self", kind: devSelf, name: hostDisplayName()}}
	for _, sc := range a.sidebarComputers() {
		out = append(out, sideDevice{key: pcKey(sc), kind: devPC, name: sc.name, pc: sc})
	}
	// Only what can be controlled from here: SSH servers stay under 设置 › 高级 and the ⌃ switcher,
	// and the phones (they control this Mac, not the other way round) are in 设置 › 连接记录.
	return out
}

// chosenDevice is the device the main area shows: the one chosen, else the connected computer, else
// this Mac.
func (a *App) chosenDevice() sideDevice {
	list := a.desktopDevices()
	for _, d := range list {
		if d.key == a.deviceSel {
			return d
		}
	}
	for _, d := range list {
		if d.kind == devPC && a.sideConnected(d.pc) {
			return d
		}
	}
	return list[0]
}

// deviceConnected is whether this row is the computer the app is connected to.
func (a *App) deviceConnected(d sideDevice) bool {
	switch d.kind {
	case devPC:
		return a.sideConnected(d.pc)
	case devSelf:
		return a.conn != nil && a.isControllingLocalMac()
	}
	return false
}

// deviceStatus is a device's line under its name, and its color.
func (a *App) deviceStatus(c *ui.Context, d sideDevice) (string, ui.Color) {
	t := c.Theme()
	switch d.kind {
	case devSelf:
		if a.deviceConnected(d) {
			return tr("已连接"), t.Success
		}
		return a.selfStatus(c)
	case devPC:
		if a.sideConnected(d.pc) && a.conn != nil {
			if a.reconnecting {
				return tr("正在重新连接…"), t.Warning
			}
			return tr("已连接 · ") + a.connectedRoute(), t.Success
		}
		return a.computerStatus(c, d.pc, true)
	case devSSH:
		return "SSH · " + d.ssh.Addr, t.TextMuted
	}
	return d.phone.status, d.phone.col(t)
}

// deviceShortStatus is the row's second line: shorter than the page's.
func (a *App) deviceShortStatus(c *ui.Context, d sideDevice) string {
	switch d.kind {
	case devSelf:
		if a.deviceConnected(d) {
			return tr("已连接")
		}
		return tr("这台 Mac")
	case devPC:
		if a.sideConnected(d.pc) && a.conn != nil {
			return a.connectedRoute()
		}
		s, _ := a.computerStatusText(d.pc, true)
		if s == "" {
			s = tr("在线")
		}
		return s
	case devSSH:
		return "SSH"
	}
	if d.phone.status == "" {
		return tr("手机")
	}
	return d.phone.status
}

func deviceSymbol(d sideDevice) (string, *ui.SVG) {
	switch {
	case d.kind == devPhone:
		return "iphone", svgPhone
	case d.kind == devSSH, d.kind == devPC && d.pc.server:
		return "server.rack", svgServer
	}
	return "laptopcomputer", svgLaptop
}

// chooseDevice shows a device in the main area.
func (a *App) chooseDevice(d sideDevice) {
	a.deviceSel = d.key
	if d.kind == devSSH {
		a.openSSH(d.ssh.ID)
		return
	}
	a.page = navDevices
	a.leaveStreamIfOpen()
}

// renderSidebarDevices is the search field and the device list, the connected computer's places under it.
func (a *App) renderSidebarDevices(c *ui.Context) {
	t := c.Theme()
	if a.page == navPreferences && a.mode != modeWindowStream {
		a.renderSidebarSettings(c) // 设置's categories in place of the devices, as in System Settings
		return
	}
	q := strings.ToLower(strings.TrimSpace(a.deviceSearch))
	devices := a.desktopDevices()
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		ui.Text(c, tr("我的设备")).FontSize(12).FontWeight(600).TextColor(t.TextMuted).Padding(0, 10, 6, 10)
		shown := 0
		for _, d := range devices {
			if q != "" && !strings.Contains(strings.ToLower(d.name), q) {
				continue
			}
			shown++
			a.renderDeviceRow(c, d)
			if a.deviceConnected(d) || (d.kind == devPC && a.sideConnected(d.pc) && a.reconnecting) {
				ui.Column(c).FillWidth().Gap(1).Padding(2, 0, 6, 22).Children(func() {
					a.renderSidebarPlaces(c)
					ui.Box(c).Height(10)
					a.renderSidebarAI(c)
				})
			}
		}
		if shown == 0 {
			ui.Text(c, tr("没有符合的设备")).FontSize(12.5).TextColor(t.TextMuted).Padding(6, 10)
		}
	})
}

// renderDeviceRow is one device: a round tile, the name, how it is. Filled with the accent while chosen.
func (a *App) renderDeviceRow(c *ui.Context, d sideDevice) {
	t := c.Theme()
	selected := false
	switch {
	case a.mode == modeWindowStream:
	case d.kind == devSSH:
		selected = a.page == navSSH && a.sshActive == d.ssh.ID
	default:
		selected = a.page == navDevices && a.chosenDevice().key == d.key
	}
	sub := a.deviceShortStatus(c, d)
	b := ui.ButtonBase(c.Key("dev-"+d.key)).FillWidth().Height(52).Padding(0, 10, 0, 8).Radius(10).Gap(10).
		AlignItems(ui.Center).Label(d.name).Selected(selected).FocusRing(false)
	nameCol, subCol := t.Text, t.TextMuted
	tile, glyph := ui.RGB(255, 255, 255), macAccent(t)
	if t.Dark {
		tile = ui.RGBA(255, 255, 255, 0.12)
	}
	switch {
	case selected:
		b.Background(macAccent(t))
		nameCol, subCol = ui.RGB(255, 255, 255), ui.RGBA(255, 255, 255, 0.82)
		tile, glyph = ui.RGBA(255, 255, 255, 0.22), ui.RGB(255, 255, 255)
	case b.Hovered():
		b.Background(t.Text.Alpha(0.045))
	}
	reachable := !(d.kind == devPhone && !d.phone.on) || selected
	if !reachable && !selected {
		glyph = t.Text.Alpha(0.45)
	}
	if d.kind == devPC || d.kind == devSelf {
		dd := d
		b.ContextMenu(func(m *ui.Menu) { a.buildDeviceMenu(m, dd) })
	}
	if d.kind == devPhone && d.phone.paired {
		p := d.phone
		b.ContextMenu(func(m *ui.Menu) {
			if m.Item(tr("移除配对")).Danger().Chosen() && a.localHost != nil {
				a.localHost.RemoveTrustedPeer(p.id)
				c.Toast(tr("已移除 ") + p.name)
			}
		})
	}
	b.Children(func() {
		ui.Box(c).Size(36, 36).Shrink(0).Children(func() {
			ui.Box(c).Fill().Radius(18).Center().Background(tile).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, map[bool]float32{true: 0, false: 0.08}[selected || t.Dark])).Children(func() {
				sym, ic := deviceSymbol(d)
				sf(c, sym, ic, 20).Color(glyph)
			})
			if a.deviceConnected(d) {
				ring := sidebarBg(t)
				if selected {
					ring = macAccent(t)
				}
				dot := t.Success
				if a.reconnecting {
					dot = t.Warning
				}
				ui.Box(c).Absolute().Right(-1).Bottom(-1).Size(11, 11).Radius(5.5).Background(dot).Border(2, ring)
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, d.name).FontSize(13.5).FontWeight(600).TextColor(nameCol).SingleLine()
			ui.Text(c, sub).FontSize(11.5).TextColor(subCol).FontFeatures("tnum").SingleLine()
		})
		if d.kind == devPC && a.connecting && a.desiredEndpoint == d.pc.ep {
			ui.Spinner(c).Size(12, 12)
		}
	})
	if b.Clicked() {
		a.chooseDevice(d)
	}
}

// buildDeviceMenu is a computer row's right click.
func (a *App) buildDeviceMenu(m *ui.Menu, d sideDevice) {
	if d.kind == devPC {
		if a.sideConnected(d.pc) {
			if m.Item(tr("查看窗口")).Chosen() {
				a.openComputer(d.pc, true)
			}
			if m.Item(tr("断开连接")).Danger().Chosen() {
				a.disconnectRemote()
				a.deviceSel = d.key
				a.page = navDevices
			}
			return
		}
		if m.Item(tr("连接")).Chosen() {
			a.deviceSel = d.key
			a.openComputer(d.pc, true)
		}
		return
	}
	if m.Item(tr("设置")).Chosen() {
		a.page = navPreferences
	}
}

// deviceArt draws a device large: a phone, a laptop, or a server's terminal.
func deviceArt(c *ui.Context, d sideDevice, dim bool, screen *ui.Bitmap, k float32) {
	t := c.Theme()
	frame := ui.Hex("#1d1d1f")
	from, to := ui.Hex("#2F7FD0"), ui.Hex("#5DB2F2")
	if dim {
		from, to = ui.Hex("#8E8E93"), ui.Hex("#C7C7CC")
	}
	shadow := ui.RGBA(0, 0, 0, 0.18)
	if t.Dark {
		frame = ui.Hex("#3A3A3C")
		shadow = ui.RGBA(0, 0, 0, 0.5)
	}
	server := d.kind == devSSH || (d.kind == devPC && d.pc.server)
	switch {
	case d.kind == devPhone:
		ui.Box(c).Size(176, 360).Radius(34).Padding(7).Background(frame).Shadow(0, 18, 40, 0, shadow).Children(func() {
			ui.Column(c).Fill().Radius(28).Clip().Gradient(from, to, 180).AlignItems(ui.Center).Padding(12, 0).Children(func() {
				ui.Box(c).Size(58, 17).Radius(9).Background(ui.RGB(0, 0, 0))
			})
		})
	default:
		// No laptop shell: the screen itself, rounded, with a soft shadow, as UU 远程 shows it.
		box := ui.Box(c).Size(420*k, 262*k).Radius(12).Clip().Shadow(0, 12, 36, 0, shadow).Margin(0, 0, 8, 0)
		switch {
		case server:
			box.Padding(16, 18).Background(ui.Hex("#141416")).Children(func() {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, "$ ssh "+d.name).FontSize(13).TextColor(ui.RGB(120, 220, 140)).SingleLine()
					ui.Text(c, "▍").FontSize(13).TextColor(ui.RGB(120, 220, 140))
				})
			})
		case screen != nil && !dim:
			box.Background(ui.RGB(0, 0, 0)).Children(func() {
				ui.Image(c, screen).Fill().Fit(ui.Cover).Label(tr("屏幕预览"))
			})
		default:
			// No still yet: a quiet block the same size, not a blue placeholder.
			box.Background(t.Text.Alpha(0.06)).Center().Children(func() {
				sf(c, "display", svgDisplay, 36*k/1.5).Color(t.Text.Alpha(0.22))
			})
		}
	}
}

// deviceAction is the soft capsule button under a device: 查看屏幕, 打开终端, 连接.
func deviceAction(c *ui.Context, key, sym string, ic *ui.SVG, label string, busy bool) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(38).Padding(0, 20, 0, 16).Radius(999).Gap(8).Center().Shrink(0).Label(label).FocusRing(false)
	bg := t.Text.Alpha(0.07)
	if b.Hovered() {
		bg = t.Text.Alpha(0.11)
	}
	b.Background(bg)
	b.Children(func() {
		if busy {
			ui.Spinner(c).Size(14, 14)
		} else {
			sf(c, sym, ic, 16).Color(t.Text.Alpha(0.85))
		}
		ui.Text(c, label).FontSize(14).FontWeight(500).SingleLine()
	})
	return b.Clicked() && !busy
}

// renderMacDeviceDetail is the chosen device, large, in the middle of the main area.
func (a *App) renderMacDeviceDetail(c *ui.Context) {
	t := c.Theme()
	d := a.chosenDevice()
	status, col := a.deviceStatus(c, d)
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MinHeight(620).AlignItems(ui.Center).Justify(ui.Center).Padding(24, 32, 40, 32).Gap(0).Children(func() {
			if a.failedMsg != "" && a.conn == nil && !a.connecting && d.kind == devPC {
				ui.Row(c).MaxWidth(520).Padding(10, 14).Margin(0, 0, 20, 0).Radius(10).AlignItems(ui.Center).Background(t.Danger.Alpha(0.1)).Children(func() {
					ui.Text(c, a.failedMsg).FontSize(12.5).TextColor(t.Danger).MinWidth(0)
				})
			}
			dim := d.kind == devPhone && !d.phone.on
			var screen *ui.Bitmap
			switch d.kind {
			case devPC:
				if a.sideConnected(d.pc) {
					a.maybeRequestScreenPeek()
				} else if !(a.connecting && a.desiredEndpoint == d.pc.ep) {
					a.maybeRemotePeek(d.pc)
				}
				screen = a.screenPeekFor(d.pc.ep)
			}
			if d.kind == devPC && !d.pc.server {
				a.renderDeviceCard(c, d, screen)
				return
			}
			if d.kind == devSelf {
				a.renderSelfDeviceHero(c, d, status, col)
				return
			}
			deviceArt(c, d, dim, screen, a.deviceArtScale(c))
			ui.Box(c).Height(26)
			ui.Text(c, d.name).FontSize(24).FontWeight(600).SingleLine()
			ui.Box(c).Height(4)
			ui.Text(c, status).FontSize(14).TextColor(col).FontFeatures("tnum").MaxWidth(480).TextAlign(ui.Center)
			ui.Box(c).Height(22)
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				a.renderDeviceActions(c, d)
			})
		})
	})
}

// renderSelfDeviceHero renders this Mac's own device page cleanly without a giant blank screen box,
// keeping its status, quick settings action, and sign-in card balanced and fully visible.
func (a *App) renderSelfDeviceHero(c *ui.Context, d sideDevice, status string, col ui.Color) {
	t := c.Theme()
	tileBg := ui.Hex("#FFFFFF")
	ringBg := t.Background
	shadow := ui.RGBA(0, 0, 0, 0.08)
	if t.Dark {
		tileBg = ui.Hex("#242529")
		shadow = ui.RGBA(0, 0, 0, 0.38)
	}
	ui.Box(c).Size(84, 84).Children(func() {
		ui.Box(c).Fill().Radius(22).Center().Background(tileBg).
			Border(0.5, t.Text.Alpha(0.10)).Shadow(0, 8, 24, 0, shadow).Children(func() {
			sf(c, "laptopcomputer", svgLaptop, 38).Color(macAccent(t))
		})
		dot := col
		if a.settings.HostOff {
			dot = t.TextMuted
		}
		ui.Box(c).Absolute().Right(-2).Bottom(-2).Size(18, 18).Radius(9).Background(dot).Border(3, ringBg)
	})
	ui.Box(c).Height(20)
	ui.Text(c, d.name).FontSize(24).FontWeight(600).SingleLine()
	ui.Box(c).Height(6)
	ui.Text(c, status).FontSize(13.5).LineHeight(1.4).TextColor(col).FontFeatures("tnum").MaxWidth(460).TextAlign(ui.Center)
	ui.Box(c).Height(20)
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		a.renderDeviceActions(c, d)
	})
	ui.Column(c).Width(480).Margin(28, 0, 0, 0).Children(func() {
		a.renderTailnetLoginCard(c)
	})
}

// renderDeviceActions is what can be done to the chosen device.
func (a *App) renderDeviceActions(c *ui.Context, d sideDevice) {
	switch d.kind {
	case devSelf:
		if deviceAction(c, "dev-act-prefs", "gearshape", svgGear, tr("共享与权限"), false) {
			a.page = navPreferences
		}
	case devPC:
		connecting := a.connecting && a.desiredEndpoint == d.pc.ep
		switch {
		case a.sideConnected(d.pc):
			sym, ic, label := "play.display", svgDisplay, tr("查看屏幕")
			if d.pc.server {
				sym, ic, label = "apple.terminal", svgTerminal, tr("打开终端")
			}
			if deviceAction(c, "dev-act-open", sym, ic, label, false) {
				switch {
				case d.pc.server:
					a.page = navTerminals
				case len(a.snapshot.Displays) > 0:
					a.openDesktop()
				default:
					a.page = navWindows
				}
			}
			if deviceAction(c, "dev-act-disc", "xmark", svgClose, tr("断开"), false) {
				a.disconnectRemote()
				a.deviceSel = d.key
				a.page = navDevices
			}
		default:
			label := tr("查看屏幕")
			if d.pc.server {
				label = tr("打开终端")
			}
			if connecting {
				label = tr("正在连接…")
			}
			if deviceAction(c, "dev-act-conn", "play.display", svgDisplay, label, connecting) {
				a.deviceSel = d.key
				a.openComputer(d.pc, true)
				if d.pc.server {
					a.page = navTerminals
				} else {
					a.wantDesktop = true // 查看屏幕: the whole desktop once it's connected
				}
			}
		}
	case devPhone:
		if d.phone.paired && deviceAction(c, "dev-act-unpair", "minus.circle", svgClose, tr("移除配对"), false) && a.localHost != nil {
			a.localHost.RemoveTrustedPeer(d.phone.id)
			c.Toast(tr("已移除 ") + d.phone.name)
			a.deviceSel = "self"
		}
	}
}

// deviceArtScale grows the laptop to nearly fill the main area, as UU 远程 shows a screen:
// the room left beside the sidebar, less the title, name and buttons under it.
func (a *App) deviceArtScale(c *ui.Context) float32 {
	w, h := c.Size()
	if !a.sideHidden {
		w -= sidebarWidth
	}
	k := min((w-96)/420, (h-290)/262)
	return max(1, min(k, 3.2))
}

// renderDeviceCard is a computer as UU 远程 shows one: its screen as a large card, 进入桌面 on
// it, and a strip of the other things to do joined to its foot; name and state above.
func (a *App) renderDeviceCard(c *ui.Context, d sideDevice, screen *ui.Bitmap) {
	t := c.Theme()
	k := a.deviceArtScale(c)
	w := 420 * k
	connected := a.sideConnected(d.pc)
	connecting := a.connecting && a.desiredEndpoint == d.pc.ep
	// open goes to a page of this computer, connecting first when it isn't.
	open := func(page navPage, desktop bool) {
		a.deviceSel = d.key
		if connected {
			if desktop && len(a.snapshot.Displays) > 0 {
				a.openDesktop()
				return
			}
			a.page = page
			return
		}
		a.openComputer(d.pc, true)
		a.page = page
		a.wantDesktop = desktop
	}
	shadow := ui.RGBA(0, 0, 0, 0.12)
	canvasBg := ui.Hex("#F3F4F7")
	if t.Dark {
		shadow = ui.RGBA(0, 0, 0, 0.5)
		canvasBg = ui.Hex("#1D1E23")
	}
	ui.Column(c).Width(w).Radius(16).Clip().Border(0.5, t.Text.Alpha(0.11)).Shadow(0, 14, 40, 0, shadow).Children(func() {
		label := tr("进入桌面")
		if connecting {
			label = tr("正在连接…")
		}
		pic := ui.ButtonBase(c.Key("dev-card-pic")).Width(w).Height(w * 0.6).Label(label).FocusRing(false)
		hover := pic.Hovered()
		pic.Children(func() {
			if screen != nil {
				ui.Box(c).Fill().Background(ui.Hex("#101114")).Children(func() {
					ui.Image(c, screen).Fill().Fit(ui.Cover).Label(tr("屏幕预览"))
				})
				shade := float32(0.32)
				if hover {
					shade = 0.44
				}
				if (a.peekLocked[d.pc.ep] && !connected) || (connected && a.snapshot.Host.ScreenLocked) {
					ui.Row(c).Absolute().Left(14).Top(14).Height(26).Padding(0, 10).Radius(999).Gap(6).AlignItems(ui.Center).
						Background(ui.RGBA(22, 23, 28, 0.62)).Children(func() {
						sf(c, "lock.fill", svgLock, 11).Color(ui.RGB(255, 255, 255))
						ui.Text(c, tr("已锁屏")).FontSize(12).FontWeight(500).TextColor(ui.RGB(255, 255, 255)).SingleLine()
					})
				}
				ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(w*0.6*0.40).
					Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, shade), 180)
				pillBg := ui.RGBA(22, 23, 28, 0.78)
				if hover {
					pillBg = macAccent(t)
				}
				ui.Row(c).Absolute().Left(0).Right(0).Bottom(24).Justify(ui.Center).Children(func() {
					ui.Row(c).Height(42).Padding(0, 22).Radius(999).Gap(9).AlignItems(ui.Center).
						Background(pillBg).Border(0.5, ui.RGBA(255, 255, 255, 0.22)).
						Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, 0.28)).Children(func() {
						if connecting {
							ui.Spinner(c).Size(15, 15)
						} else {
							sf(c, "play.display", svgDisplay, 16).Color(ui.RGB(255, 255, 255))
						}
						ui.Text(c, label).FontSize(15).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine()
						if !connecting {
							sf(c, "arrow.right", svgChevronRight, 12).Color(ui.RGBA(255, 255, 255, 0.9))
						}
					})
				})
			} else {
				ui.Column(c).Fill().Background(canvasBg).AlignItems(ui.Center).Justify(ui.Center).Gap(18).Children(func() {
					iconTile := t.Text.Alpha(0.05)
					if t.Dark {
						iconTile = ui.RGBA(255, 255, 255, 0.06)
					}
					ui.Box(c).Size(68, 68).Radius(18).Center().Background(iconTile).Border(0.5, t.Text.Alpha(0.07)).Children(func() {
						sf(c, "display", svgDisplay, 30).Color(t.Text.Alpha(0.32))
					})
					pillBg := macAccent(t)
					if hover {
						pillBg = macAccent(t).Alpha(0.88)
					}
					if connecting {
						pillBg = t.Text.Alpha(0.10)
					}
					txtCol := ui.RGB(255, 255, 255)
					if connecting {
						txtCol = t.Text
					}
					ui.Row(c).Height(40).Padding(0, 22).Radius(999).Gap(8).AlignItems(ui.Center).
						Background(pillBg).Shadow(0, 4, 14, 0, macAccent(t).Alpha(map[bool]float32{true: 0, false: 0.24}[connecting])).Children(func() {
						if connecting {
							ui.Spinner(c).Size(15, 15)
						} else {
							sf(c, "play.display", svgDisplay, 15).Color(txtCol)
						}
						ui.Text(c, label).FontSize(14.5).FontWeight(600).TextColor(txtCol).SingleLine()
						if !connecting {
							sf(c, "arrow.right", svgChevronRight, 11.5).Color(ui.RGBA(255, 255, 255, 0.9))
						}
					})
				})
			}
		})
		if pic.Clicked() && !connecting {
			open(navWindows, true)
		}
		ui.Box(c).FillWidth().Height(0.5).Background(t.Text.Alpha(0.09))
		bar := ui.Hex("#FFFFFF")
		if t.Dark {
			bar = ui.Hex("#26272B")
		}
		ui.Row(c).FillWidth().Height(54).Background(bar).AlignItems(ui.Center).Children(func() {
			items := []struct {
				key, sym string
				ic       *ui.SVG
				label    string
				page     navPage
				badge    string
				dot      bool
			}{
				{"win", "macwindow", svgWindow, tr("窗口"), navWindows, "", false},
				{"term", "apple.terminal", svgTerminal, tr("终端"), navTerminals, "", false},
				{"chat", "bubble.left.and.text.bubble.right", svgChat, tr("聊天"), navChat, "", connected && a.chatUnread > 0},
				{"ports", "arrow.left.arrow.right", svgArrows, tr("端口转发"), navPorts, func() string {
					if connected && a.forwardCount() > 0 {
						return strconv.Itoa(a.forwardCount())
					}
					return ""
				}(), false},
			}
			for i, it := range items {
				it := it
				if i > 0 {
					ui.Box(c).Width(0.5).Height(20).Background(t.Text.Alpha(0.12))
				}
				b := ui.ButtonBase(c.Key("dev-card-" + it.key)).Grow(1).Basis(0).FillHeight().Gap(7).Center().Label(it.label).FocusRing(false)
				if b.Hovered() {
					b.Background(t.Text.Alpha(0.045))
				}
				b.Children(func() {
					sf(c, it.sym, it.ic, 16).Color(t.Text.Alpha(0.78))
					ui.Text(c, it.label).FontSize(13.5).FontWeight(500).SingleLine()
					if it.dot {
						ui.Box(c).Size(6, 6).Radius(3).Background(macAccent(t))
					} else if it.badge != "" {
						ui.Box(c).Padding(1, 6).Radius(999).Background(t.Text.Alpha(0.08)).Children(func() {
							ui.Text(c, it.badge).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
						})
					}
				})
				if b.Clicked() && !connecting {
					open(it.page, false)
				}
			}
			if connected {
				ui.Box(c).Width(0.5).Height(20).Background(t.Text.Alpha(0.12))
				b := ui.ButtonBase(c.Key("dev-card-disc")).Width(54).FillHeight().Center().Label(tr("断开")).Tooltip(tr("断开连接")).FocusRing(false)
				discCol := t.Text.Alpha(0.6)
				if b.Hovered() {
					b.Background(t.Danger.Alpha(0.08))
					discCol = t.Danger
				}
				b.Children(func() { sf(c, "xmark", svgClose, 14).Color(discCol) })
				if b.Clicked() {
					a.disconnectRemote()
					a.deviceSel = d.key
					a.page = navDevices
				}
			}
		})
	})
}
