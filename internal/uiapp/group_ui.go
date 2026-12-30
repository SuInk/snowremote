package uiapp

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/gorilla/websocket"

	"anyremote/internal/devicegroup"
	"anyremote/internal/host"
)

type groupUI struct {
	members           []devicegroup.Device
	group             *devicegroup.Client
	groupHostMu       sync.Mutex
	groupHost         atomic.Pointer[host.Server]
	matchInput        string
	lastAutoSubmitted string
	pairHelpOpen      bool
	pairEdited        bool
	pairCopiedAt      time.Time
	groupCopiedAt     time.Time
	groupRemoveID     string
}

type groupDevice = acctDevice

func (a *App) linkedDevices() []acctDevice {
	devices := a.accountDevices()
	seen := make(map[string]bool, len(devices))
	for _, d := range devices {
		seen[d.DeviceID] = true
	}
	for _, d := range a.groupDevices() {
		if !seen[d.DeviceID] {
			devices = append(devices, d)
		}
	}
	return devices
}

func (a *App) groupDevices() []groupDevice {
	var list []groupDevice
	for _, d := range a.members {
		list = append(list, groupDevice{DeviceID: d.ID, DeviceName: d.Name, Platform: d.Platform, IsSelf: d.Self})
	}
	return a.withHeardNames(list)
}

func (a *App) grouped() bool { return a.group != nil && len(a.members) > 0 }
func (a *App) groupDeviceEndpoint(d groupDevice) (ep, via string) {
	for _, dh := range a.discovered {
		if dh.Host.HostID == d.DeviceID {
			if dh.Source == "group" {
				return dh.Endpoint, tr("跨网中继")
			}
			if dh.Source == "tailscale" {
				return dh.Endpoint, "Tailscale"
			}
			return dh.Endpoint, tr("局域网")
		}
	}
	return "", ""
}

// inDeviceGroup reports whether the device with this ID is one of the other group members.
func (a *App) inDeviceGroup(deviceID string) bool {
	if deviceID == "" {
		return false
	}
	for _, d := range a.groupDevices() {
		if d.DeviceID == deviceID && !d.IsSelf {
			return true
		}
	}
	return false
}

func (a *App) setupGroup() {
	g := devicegroup.New(a.authStore, accountPlatform())
	a.group = g
	a.members = g.State().Devices
	g.Accept = func(ws *websocket.Conn, id string) {
		if h := a.groupHost.Load(); h != nil {
			h.AcceptGroup(ws, id)
		} else {
			ws.Close()
		}
	}
	g.Changed = func(s devicegroup.State, removed []string) {
		keys := map[string]string{}
		for _, d := range s.Devices {
			if !d.Self {
				keys[d.ID] = d.Key
			}
		}
		a.authStore.SetGroupHosts(keys)
		a.groupHostMu.Lock()
		if h := a.groupHost.Load(); h != nil {
			h.SetGroup(g.State(), removed)
		}
		a.groupHostMu.Unlock()
		a.scanner.SetGroup(s)
		a.runUI(func() {
			a.members = s.Devices
			for _, id := range removed {
				a.disconnectOther(id)
				if a.connectedTo(id) {
					a.disconnectRemote()
				}
			}
			if s.Request != "" && !a.pairDialogOpen {
				a.openPairDialog()
				a.bringForward()
			}
		})
	}
	if !a.viewer && !a.beside {
		go g.Run(a.scanCtx)
	}
}
func matchingDigitsOnly(s string) string {
	var b [6]byte
	n := 0
	for i := 0; i < len(s) && n < 6; i++ {
		if s[i] >= '0' && s[i] <= '9' {
			b[n] = s[i]
			n++
		}
	}
	return string(b[:n])
}

func (a *App) openPairDialog() {
	a.addOpen = false
	a.pairDialogOpen = true
	a.matchInput = ""
	a.lastAutoSubmitted = ""
	a.pairHelpOpen = false
	a.pairEdited = false
}

func (a *App) showSelfPairCode() {
	a.openPairDialog()
	s := a.group.State()
	if s.Request == "" && len(s.Code) != 6 {
		a.group.Command("create", "")
	}
}

func pairSheetHeading(c *ui.Context, title, detail string) {
	t := c.Theme()
	ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(5).Children(func() {
		ui.Text(c, title).FontSize(17).FontWeight(600).TextAlign(ui.Center)
		if detail != "" {
			ui.Text(c, detail).FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted).TextAlign(ui.Center)
		}
	})
}

func pairPrimaryCapsule(c *ui.Context, key, label string, enabled bool) bool {
	t := c.Theme()
	accent := macAccent(t)
	b := ui.ButtonBase(c.Key(key)).FillWidth().Height(38).Radius(19).Center().Label(label).FocusRing(false)
	if !enabled {
		b.Disabled(true).Background(accent.Alpha(0.36))
	} else if b.Hovered() {
		b.Background(accent.Alpha(0.88))
	} else {
		b.Background(accent)
	}
	fg := ui.RGB(255, 255, 255)
	if !enabled {
		fg = ui.RGBA(255, 255, 255, 0.55)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(14).FontWeight(600).TextColor(fg).SingleLine()
	})
	return enabled && b.Clicked()
}

func pairQuietLink(c *ui.Context, key, label string, underline bool) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Padding(4, 2).Center().Label(label).FocusRing(false)
	col := t.TextMuted
	if b.Hovered() {
		col = t.Text
	}
	b.Children(func() {
		txt := ui.Text(c, label).FontSize(12.5).TextColor(col).SingleLine()
		if underline {
			txt.Underline()
		}
	})
	return b.Clicked()
}

func pairBoxFill(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#1E1E22")
	}
	return ui.Hex("#FFFFFF")
}

func (a *App) renderPairDialog(c *ui.Context) {
	macSheet(c, &a.pairDialogOpen, 420, func() {
		t := c.Theme()
		s := a.group.State()
		active := s.Phase == "code" || s.Phase == "request" || s.Phase == "waiting" || s.Phase == "starting"
		closeLabel := tr("关闭")
		if active {
			closeLabel = tr("取消匹配")
		}
		ui.Box(c).FillWidth().Children(func() {
			closeBtn := ui.ButtonBase(c.Key("group-close")).Absolute().Right(-4).Top(-4).Size(28, 28).Radius(14).
				Center().Label(closeLabel).FocusRing(false)
			if closeBtn.Hovered() {
				closeBtn.Background(t.Text.Alpha(0.10))
			} else {
				closeBtn.Background(t.Text.Alpha(0.05))
			}
			closeBtn.Children(func() {
				sf(c, "xmark", svgClose, 11).Color(t.TextMuted)
			})
			if closeBtn.Clicked() {
				a.pairDialogOpen = false
			}
			ui.Column(c).FillWidth().Padding(6, 0, 2, 0).Gap(18).Children(func() {
				a.pairControls(c)
			})
		})
	})
	if !a.pairDialogOpen {
		a.group.Command("dismiss", "")
	}
}

func (a *App) pairControls(c *ui.Context) {
	t := c.Theme()
	s := a.group.State()
	boxBg := pairBoxFill(t)

	switch s.Phase {
	case "paired":
		ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(14).Children(func() {
			ui.Box(c).Size(44, 44).Radius(22).Center().Background(t.Success.Alpha(0.16)).Children(func() {
				sf(c, "checkmark", svgCheck, 20).Color(t.Success)
			})
			pairSheetHeading(c, tr("已关联"), tr("设备已加入「设备互联」，现在可以直接连接组内的电脑。"))
			if pairPrimaryCapsule(c, "group-done", tr("完成"), true) {
				a.pairDialogOpen = false
			}
		})
		return
	case "waiting":
		pairSheetHeading(c, tr("等待对方确认"), tr("回到显示匹配码的设备，核对本机名称后点「允许关联」。"))
		ui.Column(c).FillWidth().Padding(14).Gap(4).Radius(14).AlignItems(ui.Center).Background(boxBg).Border(0.5, t.Text.Alpha(0.10)).Children(func() {
			ui.Text(c, tr("本机编号")).FontSize(11.5).TextColor(t.TextMuted)
			ui.Text(c, a.authStore.Identity().DeviceID).FontSize(12.5).Font("monospace").Selectable()
		})
		if macButton(c.Key("group-cancel-wait"), tr("取消匹配"), false).FillWidth().Height(34).Clicked() {
			a.pairDialogOpen = false
		}
		return
	}

	if s.Request != "" {
		pairSheetHeading(c, tr("允许加入设备组？"), tr("请核对设备名称和编号。只允许你正在操作的设备加入。"))
		ui.Column(c).FillWidth().Padding(14).Gap(4).Radius(14).AlignItems(ui.Center).Background(boxBg).Border(0.5, t.Text.Alpha(0.10)).Children(func() {
			ui.Text(c, askerName(s.Name)).FontSize(14).FontWeight(600)
			ui.Text(c, s.Request).FontSize(12).Font("monospace").TextColor(t.TextMuted).Selectable()
		})
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			if pairPrimaryCapsule(c, "group-approve", tr("允许关联"), true) {
				a.group.Command("approve", s.Request)
			}
			if dangerButton(c, "group-deny", tr("拒绝")) {
				a.group.Command("deny", s.Request)
			}
		})
		return
	}

	showingOwn := len(s.Code) == 6 || (s.Phase == "starting" && a.matchInput == "")
	sel := 0
	if showingOwn {
		sel = 1
	}
	ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
		switch macSegment(c, "pair-mode-seg", []string{tr("输入匹配码"), tr("查看本机匹配码")}, sel, 148) {
		case 0:
			if showingOwn {
				a.group.Command("dismiss", "")
			}
		case 1:
			if !showingOwn {
				a.matchInput = ""
				a.lastAutoSubmitted = ""
				a.pairHelpOpen = false
				a.group.Command("create", "")
			}
		}
	})

	if s.Phase == "starting" && a.matchInput == "" {
		ui.Column(c).FillWidth().Padding(32, 0).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Spinner(c).Size(18, 18)
			ui.Text(c, tr("正在生成匹配码…")).FontSize(13).TextColor(t.TextMuted)
		})
		return
	}

	if len(s.Code) == 6 {
		now := c.Now()
		left := s.Expires - now.Unix()
		if left > 0 {
			c.After(time.Second)
		}
		sub := tr("匹配码已失效")
		if left > 0 {
			sub = fmt.Sprintf(tr("仅可使用一次 · %d:%02d 后过期"), left/60, left%60)
		}
		pairSheetHeading(c, tr("本机匹配码"), sub)
		if left > 0 {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				for i := 0; i < 6; i++ {
					ch := string(s.Code[i])
					ui.Box(c.Key(fmt.Sprintf("pair-show-%d", i))).Grow(1).Height(58).Radius(12).Center().
						Background(boxBg).Border(0.5, t.Text.Alpha(0.14)).Children(func() {
						ui.Text(c, ch).FontSize(28).FontWeight(600).TextColor(macAccent(t)).SingleLine()
					})
				}
			})
			ui.Text(c, tr("在另一台设备的「关联设备」中输入上方匹配码即可完成关联")).
				FontSize(12).LineHeight(1.45).TextColor(t.TextMuted).TextAlign(ui.Center).FillWidth()
			ui.Row(c).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Gap(12).Children(func() {
				if pairQuietLink(c, "another-code", tr("重新生成"), false) {
					a.group.Command("create", "")
				}
				ui.Text(c, "·").FontSize(12.5).TextColor(t.Text.Alpha(0.28))
				if pairQuietLink(c, "cancel-code", tr("取消匹配"), false) {
					a.pairDialogOpen = false
				}
			})
		} else {
			ui.Box(c).FillWidth().Padding(14).Radius(14).Center().Background(boxBg).Border(0.5, t.Text.Alpha(0.10)).Children(func() {
				ui.Text(c, tr("匹配码已过期，请重新生成")).FontSize(13).TextColor(t.TextMuted)
			})
			if pairPrimaryCapsule(c, "regen-expired", tr("重新生成"), true) {
				a.group.Command("create", "")
			}
		}
		return
	}

	sending := s.Phase == "starting"
	pairSheetHeading(c, tr("请输入另一台设备的匹配码"), tr("在另一台设备的「关联设备」或「设备互联」中查看"))

	clean := matchingDigitsOnly(a.matchInput)
	if clean != a.matchInput {
		a.matchInput = clean
	}
	ui.Box(c.Key("pair-otp-wrap")).FillWidth().Height(56).Children(func() {
		in := ui.TextInputBase(c.Key("group-input"), &a.matchInput).Absolute().Fill().Opacity(0.01).
			AutoFocus().Autocorrect(false).Label(tr("输入对方的 6 位匹配码"))
		if in.Changed() {
			if sending {
				a.matchInput = clean
			} else {
				a.matchInput = matchingDigitsOnly(a.matchInput)
				if len(a.matchInput) < 6 {
					a.lastAutoSubmitted = ""
				}
				a.pairEdited = true
			}
		}
		if len(a.matchInput) == 6 && !sending && a.matchInput != a.lastAutoSubmitted {
			a.lastAutoSubmitted = a.matchInput
			a.pairEdited = false
			a.group.Command("join", a.matchInput)
		}
		if in.Submitted() && len(a.matchInput) == 6 && !sending {
			a.lastAutoSubmitted = a.matchInput
			a.pairEdited = false
			a.group.Command("join", a.matchInput)
		}
		focused := in.Focused()
		digits := a.matchInput
		ui.Row(c).Fill().Gap(8).IgnoreInput(true).Children(func() {
			for i := 0; i < 6; i++ {
				activeSlot := focused && (i == len(digits) || (len(digits) == 6 && i == 5))
				borderW := float32(1)
				borderCol := t.Text.Alpha(0.16)
				if activeSlot {
					borderW = 2
					borderCol = macAccent(t)
				}
				ch := ""
				if i < len(digits) {
					ch = string(digits[i])
				}
				ui.Box(c.Key(fmt.Sprintf("pair-slot-%d", i))).Grow(1).FillHeight().Radius(12).Center().
					Background(boxBg).Border(borderW, borderCol).Children(func() {
					if ch != "" {
						ui.Text(c, ch).FontSize(25).FontWeight(600).SingleLine()
					}
				})
			}
		})
	})

	errMsg := ""
	if s.Phase == "offline" {
		errMsg = tr("暂时无法使用匹配码，请稍后重试。同一 Wi-Fi 下仍可直接连接。")
	} else if !sending && !a.pairEdited && s.Message != "" {
		errMsg = tr(s.Message)
	}
	if sending {
		ui.Row(c).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Gap(7).Children(func() {
			ui.Spinner(c).Size(13, 13)
			ui.Text(c, tr("正在关联…")).FontSize(12.5).FontWeight(500).TextColor(macAccent(t))
		})
	} else if errMsg != "" {
		ui.Text(c, errMsg).FontSize(12.5).TextColor(t.Danger).TextAlign(ui.Center).FillWidth()
	}

	ui.Row(c).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Gap(12).Children(func() {
		if pairQuietLink(c, "pair-help-toggle", tr("如何找到匹配码"), true) {
			a.pairHelpOpen = !a.pairHelpOpen
		}
		if a.matchInput != "" && !sending {
			ui.Text(c, "·").FontSize(12.5).TextColor(t.Text.Alpha(0.28))
			if pairQuietLink(c, "pair-clear", tr("清空重输"), false) {
				a.matchInput = ""
				a.lastAutoSubmitted = ""
				a.pairEdited = true
			}
		}
	})

	if a.pairHelpOpen {
		copied := c.Now().Sub(a.pairCopiedAt) < 1500*time.Millisecond
		if copied {
			c.After(250 * time.Millisecond)
		}
		ui.Column(c).FillWidth().Padding(12, 14).Gap(9).Radius(13).Background(boxBg).Border(0.5, t.Text.Alpha(0.10)).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				sf(c, "laptopcomputer", svgLaptop, 13).Color(t.TextMuted)
				ui.Text(c, tr("电脑端：打开「设备互联」→ 本机旁「查看匹配码」")).FontSize(12).TextColor(t.TextMuted)
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				sf(c, "iphone", svgPhone, 13).Color(t.TextMuted)
				ui.Text(c, tr("手机端：「设置 → 设备互联」→ 本机旁「查看匹配码」")).FontSize(12).TextColor(t.TextMuted)
			})
			macRowDivider(c)
			ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("还没安装？访问")).FontSize(12).TextColor(t.TextMuted)
				if macLink(c, "pair-open-site", "snowremote.com") {
					c.OpenURL("https://snowremote.com")
				}
				ui.Text(c, tr("下载")).FontSize(12).TextColor(t.TextMuted)
				ui.Spacer(c)
				copyText := tr("复制")
				if copied {
					copyText = tr("已复制")
				}
				if macLink(c, "pair-copy-site", copyText) {
					c.WriteClipboard("https://snowremote.com")
					a.pairCopiedAt = c.Now()
				}
			})
		})
	}
}
func groupMemberPlatformComputer(platform, name string) bool {
	switch platform {
	case "ios", "android":
		return false
	case "":
		return !isPhoneName(name)
	}
	return true
}

func (a *App) renderDeviceGroup(c *ui.Context) {
	t := c.Theme()
	s := a.group.State()
	devices := make([]devicegroup.Device, len(s.Devices))
	copy(devices, s.Devices)
	hasSelf := false
	for _, d := range devices {
		if d.Self {
			hasSelf = true
			break
		}
	}
	if !hasSelf {
		devices = append([]devicegroup.Device{{
			ID:       a.authStore.Identity().DeviceID,
			Name:     thisComputerName(),
			Platform: accountPlatform(),
			Self:     true,
			Online:   true,
		}}, devices...)
	}
	for i := 0; i < len(devices); i++ {
		for j := i + 1; j < len(devices); j++ {
			rank := func(d devicegroup.Device) int {
				if d.Self {
					return 0
				}
				if d.Online {
					return 1
				}
				return 2
			}
			ri, rj := rank(devices[i]), rank(devices[j])
			if rj < ri || (rj == ri && strings.ToLower(devices[j].Name) < strings.ToLower(devices[i].Name)) {
				devices[i], devices[j] = devices[j], devices[i]
			}
		}
	}
	inGroup := len(s.Devices) > 0

	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(0, 2).Children(func() {
			ui.Text(c, tr("我的设备")).FontSize(13).FontWeight(600).TextColor(t.Text.Alpha(0.88)).Grow(1).SingleLine()
		})

		var rows []func(*ui.Context)
		for _, d := range devices {
			d := d
			rows = append(rows, func(c *ui.Context) {
				name := askerName(d.Name)
				status, dot := tr("离线"), t.TextMuted
				action := tr("移除")
				if d.Self {
					status, dot = tr("本机"), macAccent(t)
					action = tr("解除互联")
				} else if d.Online {
					status, dot = tr("在线"), t.Success
				}
				sym, ic := "iphone", svgPhone
				if groupMemberPlatformComputer(d.Platform, d.Name) {
					sym, ic = "laptopcomputer", svgLaptop
				}
				ui.Row(c.Key("grp-row-"+d.ID)).FillWidth().MinHeight(52).Padding(8, 14).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(32, 32).Radius(9).Shrink(0).Center().Background(t.Text.Alpha(0.08)).Children(func() {
						sf(c, sym, ic, 16).Color(t.Text.Alpha(0.80))
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, name).FontSize(13.5).FontWeight(500).SingleLine()
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							statusDotSmall(c, dot)
							ui.Text(c, status).FontSize(12).TextColor(t.TextMuted).SingleLine()
						})
					})
					if !d.Self || inGroup {
						if a.groupRemoveID == d.ID {
							if macButton(c.Key("keep-"+d.ID), tr("取消"), false).Clicked() {
								a.groupRemoveID = ""
							}
							if dangerButton(c, "yes-"+d.ID, tr("确认")+action) {
								a.group.Command("remove", d.ID)
								a.groupRemoveID = ""
							}
						} else if macButton(c.Key("remove-"+d.ID), action, false).Clicked() {
							a.groupRemoveID = d.ID
						}
					}
				})
			})
		}
		prefsRows(c, rows...)

		copied := c.Now().Sub(a.groupCopiedAt) < 1500*time.Millisecond
		if copied {
			c.After(250 * time.Millisecond)
		}
		ui.Column(c).FillWidth().Padding(12, 16).Gap(5).Radius(12).Background(t.Text.Alpha(0.045)).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				sf(c, "iphone", svgPhone, 12).Color(t.TextMuted)
				ui.Text(c, tr("iOS 版")).FontSize(11.5).TextColor(t.TextMuted)
				ui.Text(c, "|").FontSize(11.5).TextColor(t.Text.Alpha(0.22))
				ui.Text(c, tr("Android 版")).FontSize(11.5).TextColor(t.TextMuted)
				ui.Text(c, "|").FontSize(11.5).TextColor(t.Text.Alpha(0.22))
				sf(c, "laptopcomputer", svgLaptop, 12).Color(t.TextMuted)
				ui.Text(c, tr("Windows / Mac / Linux")).FontSize(11.5).TextColor(t.TextMuted)
			})
			ui.Text(c, tr("前往「SnowRemote」官网在其他设备下载客户端")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				siteBtn := ui.ButtonBase(c.Key("group-site-open")).Padding(2, 0).Label("snowremote.com").FocusRing(false)
				col := t.Text
				if siteBtn.Hovered() {
					col = macAccent(t)
				}
				siteBtn.Children(func() {
					ui.Text(c, "snowremote.com").FontSize(13.5).FontWeight(600).TextColor(col)
				})
				if siteBtn.Clicked() {
					c.OpenURL("https://snowremote.com")
				}
				ui.Spacer(c)
				copyLabel := tr("复制网址")
				if copied {
					copyLabel = tr("已复制")
				}
				if pairQuietLink(c, "group-site-copy", copyLabel, false) {
					c.WriteClipboard("https://snowremote.com")
					a.groupCopiedAt = c.Now()
				}
			})
		})
	})
}
func (a *App) renderGroupPrefs(c *ui.Context) {
	a.renderDeviceGroup(c)
	a.renderTailnetSummary(c)
	prefsSection(c, tr("其他网络"), func() {
		prefsRows(c, func(c *ui.Context) {
			if prefsLinkRow(c, "prefs-wireguard", "WireGuard", a.wireguardSummary()) {
				a.prefsSub = "wireguard"
			}
		}, a.systemNetworkRow)
	})
	a.renderConnectPrefs(c)
}
func (a *App) groupMark(c *ui.Context, size float32) {
	sf(c, "network", svgNetwork, size).Color(c.Theme().Accent)
}
