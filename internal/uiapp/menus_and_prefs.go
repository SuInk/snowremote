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
		{qualityAuto, tr("自动（弱网自适应 ABR）"), tr("根据延迟与缓冲实时调节分辨率与帧率")},
		{qualityTurbo60, tr("流畅优先（60 FPS）"), tr("1680px · Q74 · 低延迟高频交互")},
		{qualityHD60, tr("高清均衡（60 FPS · 2K）"), tr("2300px · Q82 · 兼顾画质与带宽")},
		{qualityRetina, tr("Retina 原画（极致文字）"), tr("3200px · Q92 · 代码与设计细节无损")},
		{qualityDataSaver, tr("省流模式（移动热点）"), tr("15 FPS · 1280px · Q52 · 极省流量")},
		{qualityCustom, tr("自定义编码参数"), fmt.Sprintf("%d FPS · %dpx · Q%d", a.settings.CustomFPS, a.settings.CustomMaxWidth, a.settings.CustomQuality)},
	}
	for _, pr := range presets {
		pr := pr
		if m.Item(pr.name).Subtitle(pr.sub).Radio(a.settings.Preset == pr.p).Chosen() {
			a.SetPreset(pr.p)
		}
	}

	m.Separator()

	m.Submenu(tr("目标帧率上限"), func(sub *ui.Menu) {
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

	m.Submenu(tr("最大传输分辨率"), func(sub *ui.Menu) {
		widths := []struct {
			w   int
			lbl string
		}{
			{3200, tr("Retina 无损上限 (3200px)")},
			{2560, tr("2K 超清 (2560px)")},
			{1920, tr("全高清 1080p (1920px)")},
			{1680, tr("桌面标准 (1680px)")},
			{1280, tr("高清 720p (1280px)")},
			{960, tr("弱网极速 (960px)")},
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

	m.Submenu(tr("图像编码清晰度 (JPEG)"), func(sub *ui.Menu) {
		quals := []struct {
			q   int
			lbl string
		}{
			{94, tr("极高 (94% · 原画锐度)")},
			{84, tr("高 (84% · 推荐日常编码)")},
			{72, tr("标准 (72% · 均衡体积)")},
			{52, tr("省流 (52% · 低带宽优化)")},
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

	m.Submenu(tr("画面缩放方式"), func(sub *ui.Menu) {
		modes := []struct {
			sm  scaleMode
			lbl string
		}{
			{scaleContain, tr("等比适应窗口（推荐）")},
			{scaleFill, tr("拉伸铺满整个视图")},
			{scaleScaleDown, tr("1:1 原始尺寸（超出时缩小）")},
		}
		for _, md := range modes {
			md := md
			if sub.Item(md.lbl).Radio(a.settings.ScaleMode == md.sm).Chosen() {
				a.settings.ScaleMode = md.sm
				a.saveSettings()
			}
		}
	})

	if m.Item(tr("自动跟随调整远端窗口尺寸")).Checked(a.settings.AutoFitRemoteWin).Chosen() {
		a.settings.AutoFitRemoteWin = !a.settings.AutoFitRemoteWin
		a.lastAutoFitW, a.lastAutoFitH = 0, 0
		a.saveSettings()
	}

	m.Submenu(tr("将远端窗口重设为标准尺寸"), func(sub *ui.Menu) {
		sizes := []struct {
			w, h float64
			lbl  string
		}{
			{1280, 800, tr("1280 × 800（紧凑笔记本）")},
			{1440, 900, tr("1440 × 900（MacBook 标准）")},
			{1680, 1050, tr("1680 × 1050（宽屏工作区）")},
			{1920, 1080, tr("1920 × 1080（1080p 显示器）")},
		}
		for _, sz := range sizes {
			sz := sz
			if sub.Item(sz.lbl).Chosen() {
				a.ResizeRemoteWindowTo(winID, sz.w, sz.h)
			}
		}
	})

	m.Separator()

	if m.Item(tr("显示左上角实时性能悬浮窗 (HUD)")).Checked(a.settings.ShowStatsHUD).Chosen() {
		a.settings.ShowStatsHUD = !a.settings.ShowStatsHUD
		a.saveSettings()
	}

	if a.win != nil {
		fsLabel := tr("进入全屏模式")
		if a.win.IsFullScreen() {
			fsLabel = tr("退出全屏模式")
		}
		if m.Item(fsLabel).Chosen() {
			a.win.ToggleFullScreen()
		}
	}
}

func (a *App) buildControlMenu(m *ui.Menu) {
	if m.Item(tr("完全控制（允许鼠标与键盘输入）")).Radio(!a.settings.ViewOnly).Chosen() {
		a.settings.ViewOnly = false
		a.saveSettings()
	}
	if m.Item(tr("仅观看模式（锁定输入防止误触）")).Radio(a.settings.ViewOnly).Chosen() {
		a.settings.ViewOnly = true
		a.saveSettings()
	}

	m.Separator()

	if m.Item(tr("绝对坐标指针直通（桌面推荐）")).Radio(!a.settings.TrackpadMode).Chosen() {
		a.settings.TrackpadMode = false
		a.saveSettings()
		a.pushStreamSettings()
	}
	if m.Item(tr("虚拟触控板相对拖动（小屏推荐）")).Radio(a.settings.TrackpadMode).Chosen() {
		a.settings.TrackpadMode = true
		a.saveSettings()
		a.pushStreamSettings()
	}

	if m.Item(tr("在画面中显示远端系统光标")).Checked(a.settings.ShowRemoteCursor).Chosen() {
		a.settings.ShowRemoteCursor = !a.settings.ShowRemoteCursor
		a.saveSettings()
		a.pushStreamSettings()
	}

	m.Separator()

	m.Submenu(tr("滚轮速度与方向"), func(sub *ui.Menu) {
		if sub.Item(tr("反转垂直滚轮方向")).Checked(a.settings.InvertScroll).Chosen() {
			a.settings.InvertScroll = !a.settings.InvertScroll
			a.saveSettings()
		}
		sub.Separator()
		speeds := []struct {
			sp  float64
			lbl string
		}{
			{0.5, tr("滚轮速度：柔和 (0.5×)")},
			{1.0, tr("滚轮速度：标准 (1.0×)")},
			{1.8, tr("滚轮速度：灵敏 (1.8×)")},
			{2.5, tr("滚轮速度：极速 (2.5×)")},
		}
		for _, s := range speeds {
			s := s
			if sub.Item(s.lbl).Radio(a.settings.ScrollSpeed == s.sp).Chosen() {
				a.settings.ScrollSpeed = s.sp
				a.saveSettings()
			}
		}
	})

	m.Submenu(tr("键盘修饰键映射"), func(sub *ui.Menu) {
		if sub.Item(tr("原生修饰键直通（Mac 控 Mac）")).Radio(!a.settings.SwapCtrlCmd).Chosen() {
			a.settings.SwapCtrlCmd = false
			a.saveSettings()
		}
		if sub.Item(tr("交换 Control ⌃ 与 Command ⌘（跨系统映射）")).Radio(a.settings.SwapCtrlCmd).Chosen() {
			a.settings.SwapCtrlCmd = true
			a.saveSettings()
		}
	})

	m.Separator()

	if m.Item(tr("粘贴时自动同步本机剪贴板")).Checked(a.settings.AutoClipboardSync).Chosen() {
		a.settings.AutoClipboardSync = !a.settings.AutoClipboardSync
		a.saveSettings()
	}
	if m.Item(tr("立即将本机剪贴板发送至远端")).Chosen() {
		a.PushClipboardToRemote()
	}
	if m.Item(tr("显示底部快捷按键与听写输入栏")).Checked(a.showTouchDock).Chosen() {
		a.showTouchDock = !a.showTouchDock
	}
}

func (a *App) buildShortcutsMenu(m *ui.Menu, winInfo protocol.WindowInfo) {
	combos := []struct {
		lbl  string
		key  string
		mods []string
	}{
		{tr("发送 ⌘ + K（AI 对话 / 命令面板）"), "k", []string{"cmd"}},
		{tr("发送 ⌘ + P（快速跳转文件）"), "p", []string{"cmd"}},
		{tr("发送 ⌘ + Enter（提交 / 执行）"), "enter", []string{"cmd"}},
		{tr("发送 Esc（停止生成 / 关闭弹窗）"), "escape", nil},
		{"---", "", nil},
		{tr("发送 ⌘ + Space（聚焦 / 搜索）"), "space", []string{"cmd"}},
		{tr("发送 ⌘ + Tab（切换远端前台应用）"), "tab", []string{"cmd"}},
		{tr("发送 Ctrl + C（中断运行任务）"), "c", []string{"ctrl"}},
		{"---", "", nil},
		{tr("发送 ⌘ + S（保存当前文件）"), "s", []string{"cmd"}},
		{tr("发送 ⌘ + Z（撤销上一步）"), "z", []string{"cmd"}},
		{tr("发送 ⌘ + Shift + Z（重做）"), "z", []string{"cmd", "shift"}},
		{tr("发送 ⌘ + R（刷新 / 重新运行）"), "r", []string{"cmd"}},
		{tr("发送 ⌘ + W（关闭远端当前标签页）"), "w", []string{"cmd"}},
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

	if m.Item(tr("强制置顶并聚焦此远端窗口")).Chosen() && a.conn != nil {
		_ = a.conn.FocusWindow(winInfo.WindowID)
	}

	// Switch between sibling windows of the same app
	for _, app := range a.snapshot.Apps {
		if app.ID == winInfo.AppID && len(app.Windows) > 1 {
			app := app
			m.Submenu(fmt.Sprintf(tr("切换「%s」其他窗口 (%d)"), app.Name, len(app.Windows)), func(sub *ui.Menu) {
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
	chName := tr("WebSocket TCP（可靠回退通道）")
	if a.rtcConnected && !a.settings.ForceTCP {
		chName = tr("WebRTC P2P UDP（超低延迟直连）")
	}
	resText := tr("等待首帧…")
	if a.lastFrameW > 0 && a.lastFrameH > 0 {
		resText = fmt.Sprintf("%d × %d px", a.lastFrameW, a.lastFrameH)
	}
	rateText := fmt.Sprintf("%d KB/s  ·  %d FPS  ·  RTT %d ms", a.bitrateKBps, a.lastFPS, a.rttMs)

	m.Item(tr("当前通道：") + chName).Subtitle(resText + "  ·  " + rateText).Disabled(true)

	m.Separator()

	if m.Item(tr("自动优先 WebRTC P2P（低延迟 UDP 直连）")).
		Subtitle(tr("弱网支持 2 次快速重传，不通时 0ms 回退 TCP")).
		Radio(!a.settings.ForceTCP).Chosen() {
		a.SetForceTCP(false)
	}
	if m.Item(tr("强制 WebSocket TCP 兼容模式")).
		Subtitle(tr("适用于严格企业内网或封锁 UDP 的防火墙环境")).
		Radio(a.settings.ForceTCP).Chosen() {
		a.SetForceTCP(true)
	}

	m.Separator()

	if m.Item(tr("在画面左上角常驻实时网络 HUD")).Checked(a.settings.ShowStatsHUD).Chosen() {
		a.settings.ShowStatsHUD = !a.settings.ShowStatsHUD
		a.saveSettings()
	}

	if m.Item(tr("立即重新握手连接")).Chosen() && a.desiredEndpoint != "" {
		a.connectToEndpoint(a.desiredEndpoint, a.desiredPIN)
	}
}

// buildWindowActionMenu populates the context / "⋯" menu for any window card in the workspace.
func (a *App) buildWindowActionMenu(m *ui.Menu, app protocol.AppEntry, win protocol.WindowInfo) {
	if m.Item(tr("以「掌机触控台」模式打开")).Chosen() {
		a.settings.ViewOnly = false
		a.saveSettings()
		a.openWindowStream(win, false)
	}
	if m.Item(tr("以「竖屏满屏重排」模式打开")).Chosen() {
		a.settings.ViewOnly = false
		a.saveSettings()
		a.openWindowStream(win, true)
	}
	if m.Item(tr("以「仅观看模式」打开（防误触）")).Chosen() {
		a.settings.ViewOnly = true
		a.saveSettings()
		a.openWindowStream(win, false)
	}

	m.Separator()

	if m.Item(tr("将远端窗口置顶聚焦")).Chosen() && a.conn != nil {
		_ = a.conn.FocusWindow(win.WindowID)
	}
	if m.Item(tr("一键还原原始宽屏尺寸")).Chosen() && a.conn != nil {
		_ = a.conn.RestoreWindows(win.WindowID)
	}

	m.Submenu(tr("重设远端窗口尺寸"), func(sub *ui.Menu) {
		for _, sz := range [][2]float64{{1280, 800}, {1440, 900}, {1680, 1050}, {1920, 1080}} {
			w, h := sz[0], sz[1]
			if sub.Item(fmt.Sprintf("%.0f × %.0f", w, h)).Chosen() {
				a.ResizeRemoteWindowTo(win.WindowID, w, h)
			}
		}
	})

	if app.InstalledCLI {
		if m.Item(tr("打开关联持久终端 (") + app.Name + ")").Chosen() {
			a.createAndOpenTerm(app.ID, app.Name)
		}
	}

	m.Separator()

	if m.Item(tr("复制窗口标题与分辨率")).Chosen() && a.hasSvc {
		a.services.WriteClipboard(fmt.Sprintf("%s — %s (%.0f×%.0f)", app.Name, win.Title, win.Bounds.Width, win.Bounds.Height))
	}
}

func (a *App) renderPermStatusRow(c *ui.Context, title, desc string, ok bool, p permissionflow.Permission, showRestart bool) {
	t := c.Theme()
	ui.Column(c.Key("perm-row-"+title)).FillWidth().Padding(12, 14).Gap(10).Children(func() {
		col := t.Warning
		stateTxt := tr("待开启")
		if ok {
			col = t.Success
			stateTxt = tr("已授权")
		}
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			statusDot(c, col)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).FillWidth().Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
					tt := ui.Text(c, title).FontSize(13).SingleLine()
					if !macStyle {
						tt.Bold()
					}
					ui.Text(c, stateTxt).FontSize(11.5).TextColor(col).Shrink(0).SingleLine()
				})
				ui.Text(c, desc).FontSize(11.5).TextColor(t.TextMuted)
			})
		})
		if !ok {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				if ui.Button(c.Key("rst-"+title), tr("重置缓存")).Grow(1).Basis(0).Clicked() {
					a.resetStaleTCCAndGuide(p)
				}
				if showRestart {
					if ui.Button(c.Key("rel-"+title), tr("重启生效")).Grow(1).Basis(0).Clicked() {
						a.relaunchSelf(0)
					}
				}
				if ui.PrimaryButton(c.Key("open-"+title), tr("系统设置…")).Grow(1.2).Basis(0).Clicked() {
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
	if !macStyle {
		a.renderPreferencesBody(c)
		return
	}
	// A Mac's settings: a second sidebar of sections on the left, the section on the right.
	t := c.Theme()
	ui.Row(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).Width(184).Shrink(0).FillHeight().Padding(6, 10, 10, 10).Gap(2).Children(func() {
			// prefsTab: 0 通用, 2 安全, 1 账号 (1 stays 账号, which other pages open).
			for _, it := range []struct {
				tab   int
				sym   string
				svg   *ui.SVG
				label string
			}{{0, "gearshape", svgGear, tr("通用")}, {2, "lock.shield", svgShield, tr("安全")}, {1, "person.crop.circle", svgUser, tr("账号")}} {
				i, it := it.tab, it
				b := ui.ButtonBase(c.Key("prefs-nav-"+it.label)).FillWidth().Height(32).Padding(0, 10).Radius(8).Gap(9).
					AlignItems(ui.Center).Justify(ui.Start).Label(it.label).FocusRing(false)
				sideFill(c, b, i == a.prefsTab)
				b.Children(func() {
					sf(c, it.sym, it.svg, 15).Color(t.Text.Alpha(0.85))
					ui.Text(c, it.label).FontSize(13).TextColor(t.Text)
				})
				if b.Clicked() {
					a.prefsTab = i
				}
			}
		})
		ui.Box(c).Width(0.5).FillHeight().Shrink(0).Background(t.Text.Alpha(0.08))
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Children(func() {
			if a.prefsTab == 1 {
				a.renderAccountPage(c)
				return
			}
			a.renderPreferencesBody(c)
		})
	})
}

func (a *App) renderPreferencesBody(c *ui.Context) {
	t := c.Theme()
	_, _, bottomSafe, _ := c.SafeArea()
	general := !macStyle || a.prefsTab == 0
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(16, 16, a.tabBarReserve(bottomSafe), 16).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(560).Gap(24).Children(func() {
				if macStyle && !general {
					a.renderMacSecurityPrefs(c)
					return
				}
				if macStyle {
					// 清晰度 and the clipboard are in a remote window's ⋯ menu.
					a.renderMacGeneralSwitches(c)
					a.renderMacAgentPrefs(c)
					a.renderMacGeneralPrefs(c)
					a.renderMacAdvanced(c)
					return
				}
				a.renderConnectionPrefs(c)

				ui.Column(c).FillWidth().Gap(8).Children(func() {
					sectionHeader(c, tr("画质"), "")
					groupedCard(c, func() {
						ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() {
							presets := []qualityPreset{qualityAuto, qualityDataSaver, qualityHD60}
							labels := []string{tr("自动"), tr("省流量"), tr("高清")}
							sel := 0
							for i, p := range presets {
								if a.settings.Preset == p {
									sel = i
								}
							}
							ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
								ui.Text(c, tr("清晰度")).FontSize(13).Grow(1)
								if i := macSelect(c, "pref-quality", labels, sel, 140); i >= 0 {
									a.settings.Preset = presets[i]
									a.saveSettings()
									a.pushStreamSettings()
								}
							})
							desc := map[qualityPreset]string{
								qualityAuto:      tr("网络好时是 Retina 原始分辨率，网络差时自动降低清晰度保持流畅。"),
								qualityDataSaver: tr("用手机流量时选这个，画面糊一些，流量少很多。"),
								qualityHD60:      tr("始终用 Retina 原始分辨率，流量最大。"),
							}[a.settings.Preset]
							if desc == "" {
								desc = tr("当前用的是窗口菜单里选的画质。")
							}
							ui.Text(c, desc).FontSize(12.5).TextColor(t.TextMuted)
						})
					})
				})

				ui.Column(c).FillWidth().Gap(8).Children(func() {
					sectionHeader(c, tr("剪贴板"), "")
					groupedCard(c, func() {
						ui.Row(c.Key("pref-clip")).FillWidth().Padding(10, 12).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, tr("粘贴时同步剪贴板")).FontSize(13)
								ui.Text(c, tr("在远程窗口里粘贴，用的是这台设备上复制的内容。")).FontSize(12).TextColor(t.TextMuted)
							})
							v := a.settings.AutoClipboardSync
							if ui.Switch(c.Key("pref-clip-sw"), &v).Label(tr("粘贴时同步剪贴板")).Changed() {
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
		sectionHeader(c, tr("连接"), "")
		groupedCard(c, func() {
			sub := tr("未登录 · 同一账号的电脑不用配对码")
			if a.signedIn() {
				sub = a.accountName()
			}
			acct := ui.ButtonBase(c.Key("pref-account")).FillWidth().Label(tr("账号"))
			acct.Children(func() { a.deviceRowBody(c, "person.crop.circle", svgUser, tr("账号"), sub, chevron) })
			if acct.Clicked() {
				a.openAccountPage()
			}
			ui.Divider(c).Margin(0, 0, 0, 52)
			sub = tr("未添加 · 不在同一网络时经网关连接")
			if a.settings.RelayURL != "" {
				sub = relayDisplayHost(a.settings.RelayURL)
				if n := a.gatewayOnlineCount(); n > 0 {
					sub += fmt.Sprintf(tr(" · %d 台电脑在线"), n)
				}
			}
			gw := ui.ButtonBase(c.Key("pref-gateway")).FillWidth().Label(tr("Connect 网关"))
			gw.Children(func() { a.deviceRowBody(c, "globe", svgNetwork, tr("Connect 网关"), sub, chevron) })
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
	if !a.menuFollowsLanguage {
		// The menu's own labels are set once: say them again in the new language.
		a.menuFollowsLanguage = true
		mygo.App.OnLocaleChanged(func(string) { a.InstallAppMenuBar() })
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{
			Label: "AnyRemote",
			Submenu: []*mygo.MenuItem{
				{Role: mygo.RoleAbout},
				updateMenuItem(),
				{Type: mygo.MenuItemSeparator},
				{
					Label:       tr("偏好设置…"),
					Accelerator: "CmdOrCtrl+,",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.OpenPreferences() })
					},
				},
				{
					Label: tr("帮别人远程协助…"),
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
			Label: tr("连接"),
			Submenu: []*mygo.MenuItem{
				{
					Label:       tr("连接到远端主机…"),
					Accelerator: "CmdOrCtrl+K",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.OpenConnectModal() })
					},
				},
				{
					Label:       tr("新建远端持久终端"),
					Accelerator: "CmdOrCtrl+T",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.createAndOpenTerm("shell", tr("终端")) })
					},
				},
				{
					Label:       tr("刷新窗口与会话列表"),
					Accelerator: "CmdOrCtrl+R",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.RefreshCurrentHost() })
					},
				},
				{Type: mygo.MenuItemSeparator},
				{
					Label: tr("返回主工作台"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.leaveStreamToBrowser() })
					},
				},
				{
					Label: tr("断开当前主机连接"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.disconnectRemote() })
					},
				},
			},
		},
		{Role: mygo.RoleEditMenu},
		{
			Label: tr("显示"),
			Submenu: []*mygo.MenuItem{
				{
					Label: tr("画质：自动（弱网自适应 ABR）"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.SetPreset(qualityAuto) })
					},
				},
				{
					Label: tr("画质：流畅优先 (60 FPS)"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.SetPreset(qualityTurbo60) })
					},
				},
				{
					Label: tr("画质：高清均衡 (2K · 60 FPS)"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.SetPreset(qualityHD60) })
					},
				},
				{
					Label: tr("画质：Retina 原画"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.SetPreset(qualityRetina) })
					},
				},
				{
					Label: tr("画质：省流模式"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.SetPreset(qualityDataSaver) })
					},
				},
				{Type: mygo.MenuItemSeparator},
				{
					Label: tr("切换自动调整远端窗口尺寸"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.settings.AutoFitRemoteWin = !a.settings.AutoFitRemoteWin
							a.lastAutoFitW, a.lastAutoFitH = 0, 0
							a.saveSettings()
						})
					},
				},
				{
					Label:       tr("切换左上角实时性能 HUD"),
					Accelerator: "CmdOrCtrl+Shift+I",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.settings.ShowStatsHUD = !a.settings.ShowStatsHUD
							a.saveSettings()
						})
					},
				},
				{
					Label:       tr("切换手机端尺寸预览（竖屏 / 横屏 / 桌面）"),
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
			Label: tr("控制"),
			Submenu: []*mygo.MenuItem{
				{
					Label: tr("切换「仅观看 / 完全控制」"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.settings.ViewOnly = !a.settings.ViewOnly
							a.saveSettings()
						})
					},
				},
				{
					Label: tr("切换「绝对坐标指针 / 虚拟触控板」"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.settings.TrackpadMode = !a.settings.TrackpadMode
							a.saveSettings()
							a.pushStreamSettings()
						})
					},
				},
				{
					Label: tr("切换「显示远端系统光标」"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.settings.ShowRemoteCursor = !a.settings.ShowRemoteCursor
							a.saveSettings()
							a.pushStreamSettings()
						})
					},
				},
				{
					Label: tr("切换「交换 Control ⌃ 与 Command ⌘」"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.settings.SwapCtrlCmd = !a.settings.SwapCtrlCmd
							a.saveSettings()
						})
					},
				},
				{
					Label: tr("切换「强制 WebSocket TCP 传输」"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							a.SetForceTCP(!a.settings.ForceTCP)
						})
					},
				},
				{Type: mygo.MenuItemSeparator},
				{
					Label: tr("立即发送本机剪贴板到远端"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.PushClipboardToRemote() })
					},
				},
				{
					Label: tr("唤醒并解锁远端 Mac"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() { a.TriggerSavedUnlockNow() })
					},
				},
			},
		},
		{
			Label: tr("远端快捷键"),
			Submenu: []*mygo.MenuItem{
				{
					Label: tr("发送 ⌘ + K（AI / 命令面板）"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							if a.activeWindow != nil {
								a.SendRemoteShortcut(a.activeWindow.WindowID, "k", "cmd")
							}
						})
					},
				},
				{
					Label: tr("发送 ⌘ + Enter（提交指令）"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							if a.activeWindow != nil {
								a.SendRemoteShortcut(a.activeWindow.WindowID, "enter", "cmd")
							}
						})
					},
				},
				{
					Label: tr("发送 Esc（取消 / 中断）"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							if a.activeWindow != nil {
								a.SendRemoteShortcut(a.activeWindow.WindowID, "escape")
							}
						})
					},
				},
				{
					Label: tr("发送 ⌘ + Space（聚焦搜索）"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.runUI(func() {
							if a.activeWindow != nil {
								a.SendRemoteShortcut(a.activeWindow.WindowID, "space", "cmd")
							}
						})
					},
				},
				{
					Label: tr("发送 Ctrl + C（中断进程）"),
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

// renderMacNetworkPrefs is the 网络 tab: the routes used when not on the same network.
func (a *App) renderMacNetworkPrefs(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("网关"), "")
		groupedCard(c, func() {
			sub := tr("未添加")
			if a.settings.RelayURL != "" {
				sub = relayDisplayHost(a.settings.RelayURL)
				if n := a.gatewayOnlineCount(); n > 0 {
					sub += fmt.Sprintf(tr(" · %d 台电脑在线"), n)
				}
			}
			gw := ui.ButtonBase(c.Key("pref-gateway")).FillWidth().Label(tr("Connect 网关"))
			gw.Children(func() {
				a.deviceRowBody(c, "globe", svgNetwork, tr("Connect 网关"), sub, func() {
					sf(c, "chevron.right", svgChevronRight, 13).Color(t.TextMuted)
				})
			})
			if gw.Clicked() {
				a.page = navGateway
				a.refreshGateway()
			}
		})
		ui.Text(c, tr("不在同一网络时，连接经这些线路转发。内容端到端加密，线路看不到。")).FontSize(11.5).TextColor(t.TextMuted).Padding(0, 4)
	})
	a.renderUUSection(c)
}
