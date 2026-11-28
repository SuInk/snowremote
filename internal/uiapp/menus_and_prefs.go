package uiapp

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - Four Rich Remote Control Toolbar Menus (Display / Control / Shortcuts / Network)

func (a *App) buildDisplayMenu(m *ui.Menu, winID uint32) {
	presets := []struct {
		p    qualityPreset
		name string
		sub  string
	}{
		{qualityAuto, "自动（弱网自适应 ABR）", "根据延迟与缓冲实时调节分辨率与帧率"},
		{qualityTurbo60, "流畅优先（60 FPS）", "1680px · Q74 · 低延迟高频交互"},
		{qualityHD60, "高清均衡（60 FPS · 2K）", "2300px · Q82 · 兼顾画质与带宽"},
		{qualityRetina, "Retina 原画（极致文字）", "3200px · Q92 · 代码与设计细节无损"},
		{qualityDataSaver, "省流模式（移动热点）", "15 FPS · 1280px · Q52 · 极省流量"},
		{qualityCustom, "自定义编码参数", fmt.Sprintf("%d FPS · %dpx · Q%d", a.settings.CustomFPS, a.settings.CustomMaxWidth, a.settings.CustomQuality)},
	}
	for _, pr := range presets {
		pr := pr
		if m.Item(pr.name).Subtitle(pr.sub).Radio(a.settings.Preset == pr.p).Chosen() {
			a.SetPreset(pr.p)
		}
	}

	m.Separator()

	m.Submenu("目标帧率上限", func(sub *ui.Menu) {
		for _, fps := range []int{15, 24, 30, 45, 60} {
			fps := fps
			active := a.settings.Preset == qualityCustom && a.settings.CustomFPS == fps
			if sub.Item(fmt.Sprintf("%d FPS", fps)).Radio(active).Chosen() {
				a.settings.Preset = qualityCustom
				a.settings.CustomFPS = fps
				a.saveSettings()
				a.pushStreamSettings()
			}
		}
	})

	m.Submenu("最大传输分辨率", func(sub *ui.Menu) {
		widths := []struct {
			w   int
			lbl string
		}{
			{3200, "Retina 无损上限 (3200px)"},
			{2560, "2K 超清 (2560px)"},
			{1920, "全高清 1080p (1920px)"},
			{1680, "桌面标准 (1680px)"},
			{1280, "高清 720p (1280px)"},
			{960, "弱网极速 (960px)"},
		}
		for _, item := range widths {
			item := item
			active := a.settings.Preset == qualityCustom && a.settings.CustomMaxWidth == item.w
			if sub.Item(item.lbl).Radio(active).Chosen() {
				a.settings.Preset = qualityCustom
				a.settings.CustomMaxWidth = item.w
				a.saveSettings()
				a.pushStreamSettings()
			}
		}
	})

	m.Submenu("图像编码清晰度 (JPEG)", func(sub *ui.Menu) {
		quals := []struct {
			q   int
			lbl string
		}{
			{94, "极高 (94% · 原画锐度)"},
			{84, "高 (84% · 推荐日常编码)"},
			{72, "标准 (72% · 均衡体积)"},
			{52, "省流 (52% · 低带宽优化)"},
		}
		for _, item := range quals {
			item := item
			active := a.settings.Preset == qualityCustom && a.settings.CustomQuality == item.q
			if sub.Item(item.lbl).Radio(active).Chosen() {
				a.settings.Preset = qualityCustom
				a.settings.CustomQuality = item.q
				a.saveSettings()
				a.pushStreamSettings()
			}
		}
	})

	m.Separator()

	m.Submenu("画面缩放方式", func(sub *ui.Menu) {
		modes := []struct {
			sm  scaleMode
			lbl string
		}{
			{scaleContain, "等比适应窗口（推荐）"},
			{scaleFill, "拉伸铺满整个视图"},
			{scaleScaleDown, "1:1 原始尺寸（超出时缩小）"},
		}
		for _, md := range modes {
			md := md
			if sub.Item(md.lbl).Radio(a.settings.ScaleMode == md.sm).Chosen() {
				a.settings.ScaleMode = md.sm
				a.saveSettings()
			}
		}
	})

	if m.Item("自动跟随调整远端窗口尺寸").Checked(a.settings.AutoFitRemoteWin).Chosen() {
		a.settings.AutoFitRemoteWin = !a.settings.AutoFitRemoteWin
		a.lastAutoFitW, a.lastAutoFitH = 0, 0
		a.saveSettings()
	}

	m.Submenu("将远端窗口重设为标准尺寸", func(sub *ui.Menu) {
		sizes := []struct {
			w, h float64
			lbl  string
		}{
			{1280, 800, "1280 × 800（紧凑笔记本）"},
			{1440, 900, "1440 × 900（MacBook 标准）"},
			{1680, 1050, "1680 × 1050（宽屏工作区）"},
			{1920, 1080, "1920 × 1080（1080p 显示器）"},
		}
		for _, sz := range sizes {
			sz := sz
			if sub.Item(sz.lbl).Chosen() {
				a.ResizeRemoteWindowTo(winID, sz.w, sz.h)
			}
		}
	})

	m.Separator()

	if m.Item("显示左上角实时性能悬浮窗 (HUD)").Checked(a.settings.ShowStatsHUD).Chosen() {
		a.settings.ShowStatsHUD = !a.settings.ShowStatsHUD
		a.saveSettings()
	}

	if a.win != nil {
		fsLabel := "进入全屏模式"
		if a.win.IsFullScreen() {
			fsLabel = "退出全屏模式"
		}
		if m.Item(fsLabel).Chosen() {
			a.win.ToggleFullScreen()
		}
	}
}

func (a *App) buildControlMenu(m *ui.Menu) {
	if m.Item("完全控制（允许鼠标与键盘输入）").Radio(!a.settings.ViewOnly).Chosen() {
		a.settings.ViewOnly = false
		a.saveSettings()
	}
	if m.Item("仅观看模式（锁定输入防止误触）").Radio(a.settings.ViewOnly).Chosen() {
		a.settings.ViewOnly = true
		a.saveSettings()
	}

	m.Separator()

	if m.Item("绝对坐标指针直通（桌面推荐）").Radio(!a.settings.TrackpadMode).Chosen() {
		a.settings.TrackpadMode = false
		a.saveSettings()
		a.pushStreamSettings()
	}
	if m.Item("虚拟触控板相对拖动（小屏推荐）").Radio(a.settings.TrackpadMode).Chosen() {
		a.settings.TrackpadMode = true
		a.saveSettings()
		a.pushStreamSettings()
	}

	if m.Item("在画面中显示远端系统光标").Checked(a.settings.ShowRemoteCursor).Chosen() {
		a.settings.ShowRemoteCursor = !a.settings.ShowRemoteCursor
		a.saveSettings()
		a.pushStreamSettings()
	}

	m.Separator()

	m.Submenu("滚轮速度与方向", func(sub *ui.Menu) {
		if sub.Item("反转垂直滚轮方向").Checked(a.settings.InvertScroll).Chosen() {
			a.settings.InvertScroll = !a.settings.InvertScroll
			a.saveSettings()
		}
		sub.Separator()
		speeds := []struct {
			sp  float64
			lbl string
		}{
			{0.5, "滚轮速度：柔和 (0.5×)"},
			{1.0, "滚轮速度：标准 (1.0×)"},
			{1.8, "滚轮速度：灵敏 (1.8×)"},
			{2.5, "滚轮速度：极速 (2.5×)"},
		}
		for _, s := range speeds {
			s := s
			if sub.Item(s.lbl).Radio(a.settings.ScrollSpeed == s.sp).Chosen() {
				a.settings.ScrollSpeed = s.sp
				a.saveSettings()
			}
		}
	})

	m.Submenu("键盘修饰键映射", func(sub *ui.Menu) {
		if sub.Item("原生修饰键直通（Mac 控 Mac）").Radio(!a.settings.SwapCtrlCmd).Chosen() {
			a.settings.SwapCtrlCmd = false
			a.saveSettings()
		}
		if sub.Item("交换 Control ⌃ 与 Command ⌘（跨系统映射）").Radio(a.settings.SwapCtrlCmd).Chosen() {
			a.settings.SwapCtrlCmd = true
			a.saveSettings()
		}
	})

	m.Separator()

	if m.Item("粘贴时自动同步本机剪贴板").Checked(a.settings.AutoClipboardSync).Chosen() {
		a.settings.AutoClipboardSync = !a.settings.AutoClipboardSync
		a.saveSettings()
	}
	if m.Item("立即将本机剪贴板发送至远端").Chosen() {
		a.PushClipboardToRemote()
	}
	if m.Item("显示底部快捷按键与听写输入栏").Checked(a.showTouchDock).Chosen() {
		a.showTouchDock = !a.showTouchDock
	}
}

func (a *App) buildShortcutsMenu(m *ui.Menu, winInfo protocol.WindowInfo) {
	combos := []struct {
		lbl  string
		key  string
		mods []string
	}{
		{"发送 ⌘ + K（AI 对话 / 命令面板）", "k", []string{"cmd"}},
		{"发送 ⌘ + P（快速跳转文件）", "p", []string{"cmd"}},
		{"发送 ⌘ + Enter（提交 / 执行）", "enter", []string{"cmd"}},
		{"发送 Esc（停止生成 / 关闭弹窗）", "escape", nil},
		{"---", "", nil},
		{"发送 ⌘ + Space（聚焦 / 搜索）", "space", []string{"cmd"}},
		{"发送 ⌘ + Tab（切换远端前台应用）", "tab", []string{"cmd"}},
		{"发送 Ctrl + C（中断运行任务）", "c", []string{"ctrl"}},
		{"---", "", nil},
		{"发送 ⌘ + S（保存当前文件）", "s", []string{"cmd"}},
		{"发送 ⌘ + Z（撤销上一步）", "z", []string{"cmd"}},
		{"发送 ⌘ + Shift + Z（重做）", "z", []string{"cmd", "shift"}},
		{"发送 ⌘ + R（刷新 / 重新运行）", "r", []string{"cmd"}},
		{"发送 ⌘ + W（关闭远端当前标签页）", "w", []string{"cmd"}},
	}
	for _, cb := range combos {
		cb := cb
		if cb.lbl == "---" {
			m.Separator()
			continue
		}
		if m.Item(cb.lbl).Disabled(a.settings.ViewOnly).Chosen() {
			a.SendRemoteShortcut(winInfo.WindowID, cb.key, cb.mods...)
		}
	}

	m.Separator()

	if m.Item("强制置顶并聚焦此远端窗口").Chosen() && a.conn != nil {
		_ = a.conn.FocusWindow(winInfo.WindowID)
	}

	// Switch between sibling windows of the same app
	for _, app := range a.snapshot.Apps {
		if app.ID == winInfo.AppID && len(app.Windows) > 1 {
			app := app
			m.Submenu(fmt.Sprintf("切换「%s」其他窗口 (%d)", app.Name, len(app.Windows)), func(sub *ui.Menu) {
				for _, sib := range app.Windows {
					sib := sib
					if sub.Item(sib.Title).Radio(sib.WindowID == winInfo.WindowID).Chosen() && sib.WindowID != winInfo.WindowID {
						a.openWindowStream(sib, a.portraitReflowActive)
					}
				}
			})
			break
		}
	}
}

func (a *App) buildNetworkMenu(m *ui.Menu) {
	chName := "WebSocket TCP（可靠回退通道）"
	if a.rtcConnected && !a.settings.ForceTCP {
		chName = "WebRTC P2P UDP（超低延迟直连）"
	}
	resText := "等待首帧…"
	if a.lastFrameW > 0 && a.lastFrameH > 0 {
		resText = fmt.Sprintf("%d × %d px", a.lastFrameW, a.lastFrameH)
	}
	rateText := fmt.Sprintf("%d KB/s  ·  %d FPS  ·  RTT %d ms", a.bitrateKBps, a.lastFPS, a.rttMs)

	m.Item("当前通道：" + chName).Subtitle(resText + "  ·  " + rateText).Disabled(true)

	m.Separator()

	if m.Item("自动优先 WebRTC P2P（低延迟 UDP 直连）").
		Subtitle("弱网支持 2 次快速重传，不通时 0ms 回退 TCP").
		Radio(!a.settings.ForceTCP).Chosen() {
		a.SetForceTCP(false)
	}
	if m.Item("强制 WebSocket TCP 兼容模式").
		Subtitle("适用于严格企业内网或封锁 UDP 的防火墙环境").
		Radio(a.settings.ForceTCP).Chosen() {
		a.SetForceTCP(true)
	}

	m.Separator()

	if m.Item("在画面左上角常驻实时网络 HUD").Checked(a.settings.ShowStatsHUD).Chosen() {
		a.settings.ShowStatsHUD = !a.settings.ShowStatsHUD
		a.saveSettings()
	}

	if m.Item("立即重新握手连接").Chosen() && a.desiredEndpoint != "" {
		a.connectToEndpoint(a.desiredEndpoint, a.desiredPIN)
	}
}

// buildWindowActionMenu populates the context / "⋯" menu for any window card in the workspace.
func (a *App) buildWindowActionMenu(m *ui.Menu, app protocol.AppEntry, win protocol.WindowInfo) {
	if m.Item("以「掌机触控台」模式打开").Chosen() {
		a.settings.ViewOnly = false
		a.saveSettings()
		a.openWindowStream(win, false)
	}
	if m.Item("以「竖屏满屏重排」模式打开").Chosen() {
		a.settings.ViewOnly = false
		a.saveSettings()
		a.openWindowStream(win, true)
	}
	if m.Item("以「仅观看模式」打开（防误触）").Chosen() {
		a.settings.ViewOnly = true
		a.saveSettings()
		a.openWindowStream(win, false)
	}

	m.Separator()

	if m.Item("将远端窗口置顶聚焦").Chosen() && a.conn != nil {
		_ = a.conn.FocusWindow(win.WindowID)
	}
	if m.Item("一键还原原始宽屏尺寸").Chosen() && a.conn != nil {
		_ = a.conn.RestoreWindows(win.WindowID)
	}

	m.Submenu("重设远端窗口尺寸", func(sub *ui.Menu) {
		for _, sz := range [][2]float64{{1280, 800}, {1440, 900}, {1680, 1050}, {1920, 1080}} {
			w, h := sz[0], sz[1]
			if sub.Item(fmt.Sprintf("%.0f × %.0f", w, h)).Chosen() {
				a.ResizeRemoteWindowTo(win.WindowID, w, h)
			}
		}
	})

	if app.InstalledCLI {
		if m.Item("打开关联持久终端 (" + app.Name + ")").Chosen() {
			a.createAndOpenTerm(app.ID, app.Name)
		}
	}

	m.Separator()

	if m.Item("复制窗口标题与分辨率").Chosen() && a.hasSvc {
		a.services.WriteClipboard(fmt.Sprintf("%s — %s (%.0f×%.0f)", app.Name, win.Title, win.Bounds.Width, win.Bounds.Height))
	}
}

func (a *App) renderPermStatusRow(c *ui.Context, title, desc string, ok bool, p permissionflow.Permission, showRestart bool) {
	t := c.Theme()
	ui.Column(c.Key("perm-row-"+title)).FillWidth().Padding(12, 14).Gap(10).Children(func() {
		col := t.Warning
		stateTxt := "待开启"
		if ok {
			col = t.Success
			stateTxt = "已授权"
		}
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			statusDot(c, col)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).FillWidth().Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(13).Bold().SingleLine()
					ui.Text(c, stateTxt).FontSize(11.5).Bold().TextColor(col).Shrink(0).SingleLine()
				})
				ui.Text(c, desc).FontSize(11.5).TextColor(t.TextMuted)
			})
		})
		if !ok {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				if ui.Button(c.Key("rst-"+title), "重置缓存").Grow(1).Basis(0).Clicked() {
					a.resetStaleTCCAndGuide(p)
				}
				if showRestart {
					if ui.Button(c.Key("rel-"+title), "重启生效").Grow(1).Basis(0).Clicked() {
						a.relaunchSelf(0)
					}
				}
				if ui.PrimaryButton(c.Key("open-"+title), "系统设置…").Grow(1.2).Basis(0).Clicked() {
					a.triggerPermissionGuide(p)
				}
			})
		}
	})
}

// MARK: - Complete Apple System-Settings-Style "偏好设置" Page

// renderPreferencesPage keeps only what people actually change. Everything else has a good default,
// and the per-window controls (仅观看, 修饰键, 传输通道) live in the window's own menus where they apply.
func (a *App) renderPreferencesPage(c *ui.Context) {
	t := c.Theme()
	_, _, bottomSafe, _ := c.SafeArea()
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(16, 16, a.tabBarReserve(bottomSafe), 16).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(560).Gap(24).Children(func() {

				a.renderConnectionPrefs(c)

				ui.Column(c).FillWidth().Gap(8).Children(func() {
					sectionHeader(c, "画质", "")
					groupedCard(c, func() {
						ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() {
							seg := ui.Row(c.Key("pref-quality")).FillWidth().Padding(3).Gap(3).Radius(10).Background(secondaryFill(t))
							segH, segR := float32(30), float32(8)
							if macStyle {
								seg.Padding(2).Gap(2).Radius(7).MaxWidth(320)
								segH, segR = 22, 5
							}
							seg.Children(func() {
								for _, q := range []struct {
									p   qualityPreset
									lbl string
								}{{qualityAuto, "自动"}, {qualityDataSaver, "省流量"}, {qualityHD60, "高清"}} {
									q := q
									on := a.settings.Preset == q.p
									b := ui.ButtonBase(c.Key("pq-" + q.lbl)).Grow(1).Basis(0).Height(segH).Radius(segR).Center().Label(q.lbl).Selected(on)
									if on {
										b.Background(t.Surface).Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.12))
									}
									b.Children(func() {
										col := t.TextMuted
										if on {
											col = t.Text
										}
										ui.Text(c, q.lbl).FontSize(13).FontWeight(500).TextColor(col).SingleLine()
									})
									if b.Clicked() {
										a.settings.Preset = q.p
										a.saveSettings()
										a.pushStreamSettings()
									}
								}
							})
							desc := map[qualityPreset]string{
								qualityAuto:      "网络好时是 Retina 原始分辨率，网络差时自动降低清晰度保持流畅。",
								qualityDataSaver: "用手机流量时选这个，画面糊一些，流量少很多。",
								qualityHD60:      "始终用 Retina 原始分辨率，流量最大。",
							}[a.settings.Preset]
							if desc == "" {
								desc = "当前用的是窗口菜单里选的画质。"
							}
							ui.Text(c, desc).FontSize(12.5).TextColor(t.TextMuted)
						})
					})
				})

				ui.Column(c).FillWidth().Gap(8).Children(func() {
					sectionHeader(c, "剪贴板", "")
					groupedCard(c, func() {
						ui.Row(c.Key("pref-clip")).FillWidth().Padding(10, 12).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, "粘贴时同步剪贴板").FontSize(13)
								ui.Text(c, "在远程窗口里粘贴，用的是这台设备上复制的内容。").FontSize(12).TextColor(t.TextMuted)
							})
							v := a.settings.AutoClipboardSync
							if ui.Switch(c.Key("pref-clip-sw"), &v).Label("粘贴时同步剪贴板").Changed() {
								a.settings.AutoClipboardSync = v
								a.saveSettings()
							}
						})
					})
				})

				if len(a.authStore.ListSavedUnlockHosts()) > 0 {
					a.renderSavedUnlockVaultSection(c)
				}

				ui.Text(c, "AnyRemote "+appVersion).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center).FillWidth()
			})
		})
	})
}

// renderConnectionPrefs holds the account and the Connect gateway: set once, so they live in settings
// rather than on the 电脑 page.
func (a *App) renderConnectionPrefs(c *ui.Context) {
	t := c.Theme()
	chevron := func() { sf(c, "chevron.right", svgChevronRight, 13).Color(t.TextMuted) }
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, "连接", "")
		groupedCard(c, func() {
			sub := "未登录 · 同一账号的电脑不用配对码"
			if a.signedIn() {
				sub = a.settings.AccountUser + " · " + relayDisplayHost(a.settings.AccountGateway)
			}
			acct := ui.ButtonBase(c.Key("pref-account")).FillWidth().Label("账号")
			acct.Children(func() { a.deviceRowBody(c, "person.crop.circle", svgUser, "账号", sub, chevron) })
			if acct.Clicked() {
				a.openAccountPage()
			}
			ui.Divider(c).Margin(0, 0, 0, 52)
			sub = "未添加 · 不在同一网络时经网关连接"
			if a.settings.RelayURL != "" {
				sub = relayDisplayHost(a.settings.RelayURL)
				if n := a.gatewayOnlineCount(); n > 0 {
					sub += fmt.Sprintf(" · %d 台电脑在线", n)
				}
			}
			gw := ui.ButtonBase(c.Key("pref-gateway")).FillWidth().Label("Connect 网关")
			gw.Children(func() { a.deviceRowBody(c, "globe", svgNetwork, "Connect 网关", sub, chevron) })
			if gw.Clicked() {
				a.page = navGateway
				a.refreshGateway()
			}
		})
	})
}

func (a *App) prefSwitchRow(c *ui.Context, key, title, desc string, target *bool, pushStream bool) {
	t := c.Theme()
	ui.Row(c.Key(key)).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13).Bold()
			ui.Text(c, desc).FontSize(11.5).TextColor(t.TextMuted)
		})
		val := *target
		if ui.Switch(c.Key(key+"-sw"), &val).Changed() {
			*target = val
			a.saveSettings()
			if pushStream {
				a.pushStreamSettings()
			}
		}
	})
}

// MARK: - Native macOS Screen Top Menu Bar (mygo.App.SetMenu)

func (a *App) InstallAppMenuBar() {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{
			Label: "AnyRemote",
			Submenu: []*mygo.MenuItem{
				{Role: mygo.RoleAbout},
				{Type: mygo.MenuItemSeparator},
				{
					Label:       "偏好设置…",
					Accelerator: "CmdOrCtrl+,",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.OpenPreferences() })
					},
				},
				{
					Label: "本机被控与配对码…",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.OpenHostSharing() })
					},
				},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleServices},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleHide},
				{Role: mygo.RoleHideOthers},
				{Role: mygo.RoleUnhide},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleQuit},
			},
		},
		{
			Label: "连接",
			Submenu: []*mygo.MenuItem{
				{
					Label:       "连接到远端主机…",
					Accelerator: "CmdOrCtrl+K",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.OpenConnectModal() })
					},
				},
				{
					Label:       "新建远端持久终端",
					Accelerator: "CmdOrCtrl+T",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.createAndOpenTerm("shell", "终端") })
					},
				},
				{
					Label:       "刷新窗口与会话列表",
					Accelerator: "CmdOrCtrl+R",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.RefreshCurrentHost() })
					},
				},
				{Type: mygo.MenuItemSeparator},
				{
					Label: "返回主工作台",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.leaveStreamToBrowser() })
					},
				},
				{
					Label: "断开当前主机连接",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.disconnectRemote() })
					},
				},
			},
		},
		{Role: mygo.RoleEditMenu},
		{
			Label: "显示",
			Submenu: []*mygo.MenuItem{
				{
					Label: "画质：自动（弱网自适应 ABR）",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.SetPreset(qualityAuto) })
					},
				},
				{
					Label: "画质：流畅优先 (60 FPS)",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.SetPreset(qualityTurbo60) })
					},
				},
				{
					Label: "画质：高清均衡 (2K · 60 FPS)",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.SetPreset(qualityHD60) })
					},
				},
				{
					Label: "画质：Retina 原画",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.SetPreset(qualityRetina) })
					},
				},
				{
					Label: "画质：省流模式",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.SetPreset(qualityDataSaver) })
					},
				},
				{Type: mygo.MenuItemSeparator},
				{
					Label: "切换自动调整远端窗口尺寸",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.settings.AutoFitRemoteWin = !a.settings.AutoFitRemoteWin
							a.lastAutoFitW, a.lastAutoFitH = 0, 0
							a.saveSettings()
						})
					},
				},
				{
					Label:       "切换左上角实时性能 HUD",
					Accelerator: "CmdOrCtrl+Shift+I",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.settings.ShowStatsHUD = !a.settings.ShowStatsHUD
							a.saveSettings()
						})
					},
				},
				{
					Label:       "切换手机端尺寸预览（竖屏 / 横屏 / 桌面）",
					Accelerator: "CmdOrCtrl+Shift+M",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.CycleMobilePreview()
						})
					},
				},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleToggleFullScreen},
			},
		},
		{
			Label: "控制",
			Submenu: []*mygo.MenuItem{
				{
					Label: "切换「仅观看 / 完全控制」",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.settings.ViewOnly = !a.settings.ViewOnly
							a.saveSettings()
						})
					},
				},
				{
					Label: "切换「绝对坐标指针 / 虚拟触控板」",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.settings.TrackpadMode = !a.settings.TrackpadMode
							a.saveSettings()
							a.pushStreamSettings()
						})
					},
				},
				{
					Label: "切换「显示远端系统光标」",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.settings.ShowRemoteCursor = !a.settings.ShowRemoteCursor
							a.saveSettings()
							a.pushStreamSettings()
						})
					},
				},
				{
					Label: "切换「交换 Control ⌃ 与 Command ⌘」",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.settings.SwapCtrlCmd = !a.settings.SwapCtrlCmd
							a.saveSettings()
						})
					},
				},
				{
					Label: "切换「强制 WebSocket TCP 传输」",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.SetForceTCP(!a.settings.ForceTCP)
						})
					},
				},
				{Type: mygo.MenuItemSeparator},
				{
					Label: "立即发送本机剪贴板到远端",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.PushClipboardToRemote() })
					},
				},
				{
					Label: "唤醒并解锁远端 Mac",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.TriggerSavedUnlockNow() })
					},
				},
			},
		},
		{
			Label: "远端快捷键",
			Submenu: []*mygo.MenuItem{
				{
					Label: "发送 ⌘ + K（AI / 命令面板）",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							if a.activeWindow != nil {
								a.SendRemoteShortcut(a.activeWindow.WindowID, "k", "cmd")
							}
						})
					},
				},
				{
					Label: "发送 ⌘ + Enter（提交指令）",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							if a.activeWindow != nil {
								a.SendRemoteShortcut(a.activeWindow.WindowID, "enter", "cmd")
							}
						})
					},
				},
				{
					Label: "发送 Esc（取消 / 中断）",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							if a.activeWindow != nil {
								a.SendRemoteShortcut(a.activeWindow.WindowID, "escape")
							}
						})
					},
				},
				{
					Label: "发送 ⌘ + Space（聚焦搜索）",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							if a.activeWindow != nil {
								a.SendRemoteShortcut(a.activeWindow.WindowID, "space", "cmd")
							}
						})
					},
				},
				{
					Label: "发送 Ctrl + C（中断进程）",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							if a.activeWindow != nil {
								a.SendRemoteShortcut(a.activeWindow.WindowID, "c", "ctrl")
							}
						})
					},
				},
			},
		},
		{Role: mygo.RoleWindowMenu},
	})
	mygo.App.SetMenu(menu)
}
