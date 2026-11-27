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

func (a *App) renderPreferencesPage(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(22, 26, 36, 26).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(760).Gap(22).Children(func() {

				// Group 1: Stream Quality & Display
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, "显示与视频编码").FontSize(12).Bold().TextColor(t.TextMuted).Padding(0, 4)
					groupedCard(c, func() {
						_, _, _, _, presetLbl, presetDesc := a.presetParams()
						ui.Row(c).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).Gap(2).Children(func() {
								ui.Text(c, "默认画质档位").FontSize(13).Bold()
								ui.Text(c, presetDesc).FontSize(11.5).TextColor(t.TextMuted)
							})
							ui.PopoverMenuButton(c.Key("pref-preset"), presetLbl, func(m *ui.Menu) {
								var dummy uint32
								if a.activeWindow != nil {
									dummy = a.activeWindow.WindowID
								}
								a.buildDisplayMenu(m, dummy)
							})
						})

						ui.Divider(c)

						// Custom FPS / Width / JPEG controls always accessible (stacks cleanly on narrow mobile viewports)!
						cw, _ := c.Size()
						if cw < 560 {
							ui.Column(c).FillWidth().Padding(12, 16).Gap(8).Children(func() {
								ui.Text(c, "自定义帧率 / 分辨率上限 / JPEG 质量").FontSize(13).Bold()
								ui.Row(c).FillWidth().Gap(8).Children(func() {
									ui.PopoverMenuButton(c.Key("pref-fps"), fmt.Sprintf("%d FPS", a.settings.CustomFPS), func(m *ui.Menu) {
										for _, fps := range []int{15, 24, 30, 45, 60} {
											fps := fps
											if m.Item(fmt.Sprintf("%d FPS", fps)).Radio(a.settings.CustomFPS == fps).Chosen() {
												a.settings.Preset = qualityCustom
												a.settings.CustomFPS = fps
												a.saveSettings()
												a.pushStreamSettings()
											}
										}
									})
									ui.PopoverMenuButton(c.Key("pref-maxw"), fmt.Sprintf("%d px", a.settings.CustomMaxWidth), func(m *ui.Menu) {
										for _, w := range []int{960, 1280, 1680, 1920, 2560, 3200} {
											w := w
											if m.Item(fmt.Sprintf("%d px", w)).Radio(a.settings.CustomMaxWidth == w).Chosen() {
												a.settings.Preset = qualityCustom
												a.settings.CustomMaxWidth = w
												a.saveSettings()
												a.pushStreamSettings()
											}
										}
									})
									ui.PopoverMenuButton(c.Key("pref-qual"), fmt.Sprintf("质量 %d%%", a.settings.CustomQuality), func(m *ui.Menu) {
										for _, q := range []int{52, 72, 84, 94} {
											q := q
											if m.Item(fmt.Sprintf("%d%%", q)).Radio(a.settings.CustomQuality == q).Chosen() {
												a.settings.Preset = qualityCustom
												a.settings.CustomQuality = q
												a.saveSettings()
												a.pushStreamSettings()
											}
										}
									})
								})
							})
						} else {
							ui.Row(c).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
								ui.Column(c).Grow(1).Gap(2).Children(func() {
									ui.Text(c, "自定义帧率 / 分辨率上限 / JPEG 质量").FontSize(13).Bold()
									ui.Text(c, "手动调节任意一项将切换至「自定义编码参数」档位").FontSize(11.5).TextColor(t.TextMuted)
								})
								ui.PopoverMenuButton(c.Key("pref-fps"), fmt.Sprintf("%d FPS", a.settings.CustomFPS), func(m *ui.Menu) {
									for _, fps := range []int{15, 24, 30, 45, 60} {
										fps := fps
										if m.Item(fmt.Sprintf("%d FPS", fps)).Radio(a.settings.CustomFPS == fps).Chosen() {
											a.settings.Preset = qualityCustom
											a.settings.CustomFPS = fps
											a.saveSettings()
											a.pushStreamSettings()
										}
									}
								})
								ui.PopoverMenuButton(c.Key("pref-maxw"), fmt.Sprintf("%d px", a.settings.CustomMaxWidth), func(m *ui.Menu) {
									for _, w := range []int{960, 1280, 1680, 1920, 2560, 3200} {
										w := w
										if m.Item(fmt.Sprintf("%d px", w)).Radio(a.settings.CustomMaxWidth == w).Chosen() {
											a.settings.Preset = qualityCustom
											a.settings.CustomMaxWidth = w
											a.saveSettings()
											a.pushStreamSettings()
										}
									}
								})
								ui.PopoverMenuButton(c.Key("pref-qual"), fmt.Sprintf("质量 %d%%", a.settings.CustomQuality), func(m *ui.Menu) {
									for _, q := range []int{52, 72, 84, 94} {
										q := q
										if m.Item(fmt.Sprintf("%d%%", q)).Radio(a.settings.CustomQuality == q).Chosen() {
											a.settings.Preset = qualityCustom
											a.settings.CustomQuality = q
											a.saveSettings()
											a.pushStreamSettings()
										}
									}
								})
							})
						}

						ui.Divider(c)

						scaleLabel := "等比适应"
						if a.settings.ScaleMode == scaleFill {
							scaleLabel = "拉伸铺满"
						} else if a.settings.ScaleMode == scaleScaleDown {
							scaleLabel = "1:1 原始像素"
						}
						ui.Row(c).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).Gap(2).Children(func() {
								ui.Text(c, "远端画面缩放方式").FontSize(13).Bold()
								ui.Text(c, "控制远端窗口画面在本地画布内的缩放比例与鼠标坐标映射").FontSize(11.5).TextColor(t.TextMuted)
							})
							ui.PopoverMenuButton(c.Key("pref-scale"), scaleLabel, func(m *ui.Menu) {
								if m.Item("等比适应窗口（推荐）").Radio(a.settings.ScaleMode == scaleContain).Chosen() {
									a.settings.ScaleMode = scaleContain
									a.saveSettings()
								}
								if m.Item("拉伸铺满视图").Radio(a.settings.ScaleMode == scaleFill).Chosen() {
									a.settings.ScaleMode = scaleFill
									a.saveSettings()
								}
								if m.Item("1:1 原始尺寸居中").Radio(a.settings.ScaleMode == scaleScaleDown).Chosen() {
									a.settings.ScaleMode = scaleScaleDown
									a.saveSettings()
								}
							})
						})

						ui.Divider(c)
						a.prefSwitchRow(c, "pref-autofit", "自动跟随调整远端窗口尺寸", "拖拽改变本地视图大小时，同步通过 AXUIElement 调整远端应用窗口大小", &a.settings.AutoFitRemoteWin, false)
						ui.Divider(c)
						a.prefSwitchRow(c, "pref-hud", "常驻左上角实时性能 HUD", "在远程窗口左上角显示传输通道、分辨率、FPS、RTT 与实时码率", &a.settings.ShowStatsHUD, false)
					})
				})

				// Group 2: Mouse, Trackpad & Keyboard
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, "鼠标、滚轮与键盘控制").FontSize(12).Bold().TextColor(t.TextMuted).Padding(0, 4)
					groupedCard(c, func() {
						a.prefSwitchRow(c, "pref-viewonly", "仅观看模式（防误触锁定）", "开启后仅实时观看远端画面，不发送任何鼠标点击、滚动与键盘按键", &a.settings.ViewOnly, false)
						ui.Divider(c)
						a.prefSwitchRow(c, "pref-trackpad", "虚拟触控板相对拖动模式", "手指或鼠标在任意位置滑动驱动虚拟准星，适合手机与小尺寸屏幕", &a.settings.TrackpadMode, true)
						ui.Divider(c)
						a.prefSwitchRow(c, "pref-rcursor", "在视频流中合成远端系统光标", "默认关闭以避免桌面端双光标延迟；在仅观看或触控模式下建议开启", &a.settings.ShowRemoteCursor, true)
						ui.Divider(c)
						a.prefSwitchRow(c, "pref-swapmod", "交换 Control ⌃ 与 Command ⌘ 修饰键", "使用 Windows / Linux 键盘远程操作 macOS，或从 Mac 操作 Linux 时更顺手", &a.settings.SwapCtrlCmd, false)
						ui.Divider(c)
						a.prefSwitchRow(c, "pref-invscroll", "反转垂直滚轮滚动方向", "切换自然滚动与传统鼠标滚轮方向", &a.settings.InvertScroll, false)
						ui.Divider(c)

						ui.Row(c).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).Gap(2).Children(func() {
								ui.Text(c, "滚轮速度倍率").FontSize(13).Bold()
								ui.Text(c, "调节双指触控板与物理滚轮向远端窗口注入的像素步进倍率").FontSize(11.5).TextColor(t.TextMuted)
							})
							ui.PopoverMenuButton(c.Key("pref-scrollspd"), fmt.Sprintf("%.1f×", a.settings.ScrollSpeed), func(m *ui.Menu) {
								for _, sp := range []float64{0.5, 1.0, 1.8, 2.5} {
									sp := sp
									if m.Item(fmt.Sprintf("%.1f×", sp)).Radio(a.settings.ScrollSpeed == sp).Chosen() {
										a.settings.ScrollSpeed = sp
										a.saveSettings()
									}
								}
							})
						})
					})
				})

				// Group 3: Saved Mac Auto-Unlock Vault + Network Transport & Clipboard
				a.renderSavedUnlockVaultSection(c)

				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, "网络传输与剪贴板").FontSize(12).Bold().TextColor(t.TextMuted).Padding(0, 4)
					groupedCard(c, func() {
						ui.Row(c).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).Gap(2).Children(func() {
								ui.Text(c, "强制使用 WebSocket TCP 兼容模式").FontSize(13).Bold()
								ui.Text(c, "默认优先使用 WebRTC P2P UDP；若处于严格限制 UDP 的企业防火墙网络可开启此项").FontSize(11.5).TextColor(t.TextMuted)
							})
							ft := a.settings.ForceTCP
							if ui.Switch(c.Key("pref-forcetcp"), &ft).Changed() {
								a.SetForceTCP(ft)
							}
						})
						ui.Divider(c)
						a.prefSwitchRow(c, "pref-clipsync", "粘贴时自动同步双向剪贴板", "按下 ⌘V / Ctrl+V 时自动将本机剪贴板最新文本同步至远端", &a.settings.AutoClipboardSync, false)
						ui.Divider(c)
						ui.Row(c).FillWidth().Padding(12, 16).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).Gap(2).Children(func() {
								ui.Text(c, "恢复出厂默认偏好设置").FontSize(13).Bold()
								ui.Textf(c, "配置文件路径：%s", settingsFilePath(a.configDir)).FontSize(11).TextColor(t.TextMuted).SingleLine()
							})
							if ui.Button(c, "恢复默认").Clicked() {
								a.settings = defaultUserSettings()
								a.saveSettings()
								a.SetForceTCP(false)
								a.pushStreamSettings()
								c.Toast("已恢复默认设置")
							}
						})
					})
				})

			})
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
