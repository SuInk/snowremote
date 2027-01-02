package uiapp

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/platform"
	"anyremote/internal/tailnet"
	"anyremote/internal/wgnet"
)

// MARK: - Settings
//
// Beside the sidebar 设置 is three pages (prefs_desktop.go): 通用 with whether other devices can control
// this computer, 服务器 and 网络. 清晰度 and the sound are in a remote window's ⋯ menu, where they're
// changed while connected. 公告 have no switch: they are few, and important when one notifies.

// keepHostUp starts this computer's host again when it isn't running (the port was taken at launch,
// say), so nothing has to be switched on for other devices to come in.
func (a *App) keepHostUp() {
	if a.hostKeep {
		return
	}
	a.hostKeep = true
	go func() {
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-a.scanCtx.Done():
				return
			case <-tick.C:
				a.runUI(a.retryEmbeddedHost)
			}
		}
	}()
}

func (a *App) retryEmbeddedHost() {
	if a.hostKeep && !a.settings.HostOff && a.localHost == nil {
		a.startEmbeddedHost()
	}
}

// awakeMinBattery is the charge, in percent, below which a laptop that isn't plugged in may sleep.
const awakeMinBattery = 20

// Replaced in tests: how the battery is read, and how often.
var (
	readBattery  = platform.ReadBattery
	batteryEvery = 30 * time.Second
)

// watchBattery looks at the battery now and every 30 seconds (batteryEvery), and lets the computer sleep while it
// is low (applyKeepAwake), then keeps it awake again once it is plugged in or charged.
func (a *App) watchBattery() {
	for {
		b, ok := readBattery()
		low := ok && b.Below(awakeMinBattery)
		a.runUI(func() {
			a.hasBattery = ok
			if a.batteryLow != low {
				a.batteryLow = low
				a.applyKeepAwake()
			}
		})
		time.Sleep(batteryEvery)
	}
}

// applyKeepAwake keeps this computer from sleeping on its own, so other devices can reach it; the
// display still sleeps. A laptop on battery may sleep once it is low. It ends with the app.
func (a *App) applyKeepAwake() {
	if a.simulateMobile {
		return
	}
	if !a.batteryWatched && isDesktopOS() {
		a.batteryWatched = true
		go a.watchBattery()
	}
	want := !a.settings.KeepAwakeOff && !a.batteryLow && !a.settings.HostOff
	if runtime.GOOS == "darwin" {
		a.applyLidAwake(want && a.settings.LidAwake)
	}
	if runtime.GOOS == "windows" {
		// SetThreadExecutionState, held by a thread of this process: it ends with the app.
		platform.KeepSystemAwake(want)
		return
	}
	if runtime.GOOS == "linux" {
		if want == (a.awakeCmd != nil) {
			return
		}
		if !want {
			_ = a.awakeCmd.Process.Kill()
			_ = a.awakeCmd.Wait()
			a.awakeCmd = nil
			return
		}
		// systemd-inhibit holds a sleep lock while its child runs; the child is this app's pid
		// waiter, so the lock ends with the app.
		if path, err := exec.LookPath("systemd-inhibit"); err == nil {
			cmd := exec.Command(path, "--what=sleep:idle", "--who=SnowRemote", "--why="+tr("保持唤醒"), "--mode=block",
				"sh", "-c", "while kill -0 "+strconv.Itoa(os.Getpid())+" 2>/dev/null; do sleep 5; done")
			if cmd.Start() == nil {
				a.awakeCmd = cmd
			}
		}
		return
	}
	if runtime.GOOS != "darwin" {
		return
	}
	if want == (a.awakeCmd != nil) {
		return
	}
	if !want {
		_ = a.awakeCmd.Process.Kill()
		_ = a.awakeCmd.Wait()
		a.awakeCmd = nil
		return
	}
	// -i holds on battery too; -s only while plugged in, but it is the stronger one.
	cmd := exec.Command("/usr/bin/caffeinate", "-i", "-s", "-w", strconv.Itoa(os.Getpid()))
	if cmd.Start() == nil {
		a.awakeCmd = cmd
	}
}

// renderMacThisMacPrefs is 设置. Beside the sidebar it is three pages (renderDesktopPrefs); the narrow
// layout has a page listing finer ones, by prefsSub, grouped by who controls whom (prefsGroups).
func (a *App) renderMacThisMacPrefs(c *ui.Context) {
	if a.desktop {
		a.renderDesktopPrefs(c)
		return
	}
	switch a.prefsSub {
	case "mcp":
		a.renderMCPPreferences(c)
	case "general":
		if isDesktopOS() && !a.simulateMobile {
			prefsSection(c, tr("启动和关闭"), func() {
				prefsRows(c, a.loginRow, a.stayRow, a.quitRow)
			})
		}
		prefsSection(c, tr("语言"), func() { prefsRows(c, a.languageRow) })
		prefsSection(c, tr("更新"), func() { prefsRows(c, append([]func(*ui.Context){a.versionRow}, a.updateRows()...)...) })
		prefsSection(c, tr("隐私政策"), func() { prefsRows(c, a.privacyPolicyRow) })
	case "host":
		if isDesktopOS() && !a.simulateMobile {
			rows := []func(*ui.Context){a.awakeRow}
			if a.lidRowShows() {
				rows = append(rows, a.lidRow)
			}
			if a.adminRowShows() {
				rows = append(rows, a.adminRow)
			}
			if activeRDP() {
				rows = append(rows, a.rdpRow)
			}
			if a.lanRowShows() {
				rows = append(rows, a.lanFirewallRow)
			}
			if runtime.GOOS == "windows" {
				rows = append(rows, a.phoneFitRow)
			}
			prefsRows(c, append(rows, a.turnedOffRows()...)...)
			if mic := a.micRows(); len(mic) > 0 {
				prefsSection(c, tr("手机麦克风"), func() { prefsRows(c, mic...) })
			}
			if vdd := a.windowsVDDRows(); len(vdd) > 0 {
				prefsSection(c, tr("虚拟显示器"), func() { prefsRows(c, vdd...) })
			}
		}
		if a.localHost != nil {
			groupedCard(c, func() { a.renderMacAddrRow(c) })
		}
	case "control":
		a.renderControlPrefs(c)
		prefsSection(c, tr("服务器"), func() { a.renderSSHServersCard(c) })
	case "creds":
		groupedCard(c, func() { a.credsRow(c, a.openSSHCreds) })
	case "connlog":
		a.renderConnectionLog(c)
	case "tailscale":
		a.renderTailnetSection(c)
	case "tailnet-account":
		a.renderTailnetAccount(c)
	case "tailnet-add":
		a.renderTailnetAdd(c)
	case "wireguard":
		a.renderWireGuardSection(c)
	case "notifications":
		a.renderNotificationSettings(c)
	case "feedback":
		a.renderFeedbackPrefs(c)
	default:
		a.renderPhonePrefs(c)
	}
}

// prefsRows is a card of rows with a line between each two.
func prefsRows(c *ui.Context, rows ...func(*ui.Context)) {
	groupedCard(c, func() {
		for i, row := range rows {
			if i > 0 {
				macRowDivider(c)
			}
			row(c)
		}
	})
}

// prefsSection is a titled group of settings.
func prefsSection(c *ui.Context, title string, body func()) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, title, "")
		body()
	})
}

// renderPhonePrefs is 设置 in the phone layout: the account, whether this Mac can be controlled, and
// the pages the sidebar lists elsewhere, in the same groups.
func (a *App) renderPhonePrefs(c *ui.Context) {
	t := c.Theme()
	row := func(key, title, value string) bool {
		b := ui.ButtonBase(c.Key(key)).FillWidth().MinHeight(44).Padding(8, 16).Gap(12).
			AlignItems(ui.Center).Label(title).FocusRing(false)
		b.Children(func() {
			ui.Text(c, title).FontSize(13).Grow(1)
			if value != "" {
				ui.Text(c, value).FontSize(12.5).TextColor(t.TextMuted)
			}
			sf(c, "chevron.right", svgChevronRight, 10).Color(t.TextMuted)
		})
		return b.Clicked()
	}
	pages := func(keys ...string) {
		for i, key := range keys {
			if i > 0 {
				macRowDivider(c)
			}
			value := ""
			switch key {
			case "tailscale":
				value = a.tailscaleSummary()
			case "wireguard":
				value = a.wireguardSummary()
			case "connlog":
				value = a.connLogSummary()
			}
			if row("prefs-row-"+key, prefsSubTitles()[key], value) {
				a.prefsSub = key
			}
		}
	}
	a.renderAccountGroup(c)
	prefsRows(c, func(c *ui.Context) {
		if row("prefs-device-group", tr("设备互联"), tr("我的设备组")) {
			a.page = navDeviceGroup
		}
	})
	prefsRows(c, a.hostControlRow)
	a.renderPermsMissing(c)
	for _, g := range prefsGroups() {
		g := g
		card := func() {
			groupedCard(c, func() {
				if g.keys[0] == "host" && a.localHost != nil {
					if row("prefs-phones", tr("手机和当前连接"), fmt.Sprint(len(a.myPhones()))) {
						a.page = navHostSharing
					}
					macRowDivider(c)
				}
				pages(g.keys...)
				if g.keys[0] == "control" && isDesktopOS() && !a.simulateMobile {
					macRowDivider(c)
					pages("mcp")
				}
			})
		}
		if g.title == "" {
			card()
		} else {
			prefsSection(c, g.title, card)
		}
	}
	ui.Text(c, "SnowRemote "+shownVersion()).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center).FillWidth()
}

// renderControlPrefs is how other computers are shown and heard here, in the narrow layout; beside
// the sidebar both are in a remote window's ⋯ menu.
func (a *App) renderControlPrefs(c *ui.Context) {
	groupedCard(c, func() {
		macSettingRow(c, tr("播放电脑的声音"), tr("远程控制时同步播放远端电脑的音频。"), func() {
			on := !a.settings.SoundOff
			if macSwitch(c.Key("gen-sound"), &on).Label(tr("播放电脑的声音")).Changed() {
				a.settings.SoundOff = !on
				a.saveSettings()
				a.syncAudio()
			}
		})
		macRowDivider(c)
		macSettingRow(c, tr("画质"), tr("自动模式下匹配窗口清晰度，并随网络实时调节。"), func() {
			presets := []qualityPreset{qualityAuto, qualityRetina, qualityTurbo60, qualityDataSaver}
			cur := a.settings.Preset
			if cur == qualityHD60 {
				cur = qualityRetina
			}
			sel := 0
			for i, p := range presets {
				if cur == p {
					sel = i
				}
			}
			if i := macSelect(c, "pref-quality", []string{tr("自动"), tr("原画"), tr("流畅"), tr("省流量")}, sel, 148); i >= 0 {
				a.SetPreset(presets[i])
			}
		})
		macRowDivider(c)
		macSettingRow(c, tr("编码方式"), tr("直连高清自动启用 HEVC 4:4:4，其余优先 HEVC、兼容回退 H.264。"), func() {
			ids := []string{""}
			labels := []string{tr("自动")}
			if platform.CanDecodeVideoRGBA() {
				ids = append(ids, "hevc444")
				labels = append(labels, "HEVC 4:4:4")
			}
			if platform.CanDecodeHEVC() {
				ids = append(ids, "hevc")
				labels = append(labels, "HEVC (H.265)")
			}
			ids = append(ids, "h264")
			labels = append(labels, "H.264")
			sel := 0
			for i, id := range ids {
				if a.settings.StreamCodec == id {
					sel = i
				}
			}
			if i := macSelect(c, "pref-codec", labels, sel, 148); i >= 0 {
				a.SetStreamCodecPref(ids[i])
			}
		})
		macRowDivider(c)
		macSettingRow(c, tr("帧率上限"), tr("跟随画质档位与屏幕刷新率，弱网自动降帧。"), func() {
			fpsVals := []int{0, 30, 60, 120}
			labels := []string{tr("自动"), tr("30 帧"), tr("60 帧"), tr("120 帧")}
			sel := 0
			for i, v := range fpsVals {
				if a.settings.StreamFPS == v {
					sel = i
				}
			}
			if i := macSelect(c, "pref-fps", labels, sel, 148); i >= 0 {
				a.SetStreamFPSPref(fpsVals[i])
			}
		})
		macRowDivider(c)
		a.autoHideStreamBarRow(c)
	})
}

// prefsSubTitles names the narrow layout's pages of 设置, by prefsSub.
func prefsSubTitles() map[string]string {
	return map[string]string{"mcp": "MCP", "general": tr("通用"), "host": tr("权限和共享"), "control": tr("声音和服务器"),
		"tailscale": "Tailscale", "wireguard": "WireGuard", "creds": tr("凭证"), "connlog": tr("连接记录"),
		"tailnet-account": tr("Tailscale 账号"), "tailnet-add": tr("自建服务器"), "notifications": tr("通知设置"), "feedback": tr("反馈")}
}

// prefsGroup is a titled run of 设置's pages.
type prefsGroup struct {
	title string
	keys  []string
}

// prefsGroups is how the narrow layout lists them: the app
// itself, others controlling this computer (and who did), this one controlling others (and the keys it
// signs in to servers with), and the networks both go over.
func prefsGroups() []prefsGroup {
	controlled := tr("其他设备控制这台电脑")
	if runtime.GOOS == "darwin" {
		controlled = tr("其他设备控制这台 Mac")
	}
	return []prefsGroup{
		{"", []string{"general"}},
		{controlled, []string{"host", "connlog"}},
		{tr("控制别的电脑"), []string{"control", "creds"}},
		{tr("网络"), []string{"tailscale", "wireguard"}},
		{"", []string{"notifications", "feedback"}},
	}
}

// tailscaleSummary is the Tailscale row's value on 设置: 已连接 · N 台在线, 未登录 or 未开启.
func (a *App) tailscaleSummary() string {
	if !a.settings.TailnetOn {
		return tr("未开启")
	}
	st := tailnet.Current()
	switch st.State {
	case tailnet.StateRunning:
		n := 0
		for _, p := range st.Peers {
			if p.Online {
				n++
			}
		}
		return fmt.Sprintf(tr("已连接 · %d 台在线"), n)
	case tailnet.StateNeedsLogin:
		return tr("未登录")
	}
	return tr("正在启动…")
}

// wireguardSummary is the WireGuard row's value: 已连接, 正在连接 or 未开启.
func (a *App) wireguardSummary() string {
	if !a.settings.WireGuardOn {
		return tr("未开启")
	}
	if a.wg.status.State == wgnet.StateRunning {
		return tr("已连接")
	}
	return tr("正在启动…")
}

func (a *App) loginRow(c *ui.Context) {
	label, hint := tr("开机时打开"), tr("登录系统后自动打开，停在登录界面时不会启动")
	if Windows7Build() {
		label = tr("登录后在托盘启动")
		hint = tr("开启后，登录 Windows 时自动启动，关闭窗口后仍在后台运行。")
	}
	macSettingRow(c, label, hint, func() {
		on := a.openAtLogin()
		if macSwitch(c.Key("gen-login"), &on).Label(label).Changed() {
			var system loginSystem
			if a.win != nil {
				system = mygo.App
			}
			if err := a.changeLoginPreference(system, on, Windows7Build()); err != nil {
				c.Toast(err.Error())
			}
		}
	})
}

// stayRow is what closing the window does.
func (a *App) stayRow(c *ui.Context) {
	stay, hint := closeStaysTextFor(runtime.GOOS, a.trayAvailable())
	macSettingRow(c, stay, hint, func() {
		on := !a.settings.QuitOnClose
		if macSwitch(c.Key("gen-stay"), &on).Label(stay).Changed() {
			a.settings.QuitOnClose = !on
			a.saveSettings()
		}
	})
}

func (a *App) quitRow(c *ui.Context) {
	macSettingRow(c, tr("退出 SnowRemote"), tr("停止后台被控服务并完全退出程序。"), func() {
		if ui.Button(c.Key("gen-quit"), tr("退出")).TextColor(c.Theme().Danger).Clicked() {
			mygo.App.Quit()
		}
	})
}

func (a *App) awakeRow(c *ui.Context) {
	hint := tr("屏幕照常关闭")
	if a.hasBattery {
		hint = tr("没接电源、电量低于 20% 时仍会睡眠")
	}
	macSettingRow(c, tr("保持唤醒"), hint, func() {
		on := !a.settings.KeepAwakeOff
		if macSwitch(c.Key("gen-awake"), &on).Label(tr("保持唤醒")).Changed() {
			a.settings.KeepAwakeOff = !on
			a.saveSettings()
			a.applyKeepAwake()
		}
	})
}

func (a *App) phoneFitRow(c *ui.Context) {
	title := tr("手机连接时自适应窗口尺寸")
	hint := tr("手机竖屏连接时自动调整前台窗口和屏幕比例；关闭后保持本机窗口尺寸与位置不变。")
	macSettingRow(c, title, hint, func() {
		on := !a.settings.PhoneFitOff
		if macSwitch(c.Key("host-phonefit"), &on).Label(title).Changed() {
			a.settings.PhoneFitOff = !on
			platform.SetPhoneFitDisabled(a.settings.PhoneFitOff)
			a.saveSettings()
		}
	})
}

// lidRowShows: 合盖也保持唤醒 is for a MacBook that is kept awake.
func (a *App) lidRowShows() bool {
	return runtime.GOOS == "darwin" && a.hasBattery && !a.settings.KeepAwakeOff
}

func (a *App) lidRow(c *ui.Context) {
	macSettingRow(c, tr("合盖也保持唤醒"), a.lidSubtitle(), func() {
		on := a.settings.LidAwake || a.lidAsking
		if macSwitch(c.Key("gen-lid"), &on).Label(tr("合盖也保持唤醒")).Changed() {
			a.setLidAwake(!a.settings.LidAwake)
		}
	})
}

func (a *App) renderNotificationSettings(c *ui.Context) {
	row := func(key, label string, off *bool) func(*ui.Context) {
		return func(c *ui.Context) {
			macSettingRow(c, label, "", func() {
				on := !*off
				if macSwitch(c.Key(key), &on).Label(label).Changed() {
					*off = !on
					a.saveSettings()
				}
			})
		}
	}
	prefsRows(c,
		row("notify-connect", tr("有设备连接时通知"), &a.settings.ConnectNotifyOff),
		row("notify-message", tr("收到消息时通知"), &a.settings.MessageNotifyOff),
		row("notify-file", tr("收到文件时通知"), &a.settings.FileNotifyOff),
		row("notify-announcement", tr("有新公告时通知"), &a.settings.AnnouncementNotifyOff),
		row("notify-reply", tr("收到反馈回复时通知"), &a.settings.ReplyNotifyOff),
	)
}

// turnedOffRows are the switches no longer offered: on for everyone, except who turned one off before.
// They stay off for them, and can be turned on again here.
func (a *App) turnedOffRows() []func(*ui.Context) {
	var rows []func(*ui.Context)
	if a.settings.ClipboardShareOff {
		rows = append(rows, a.clipboardRow)
	}
	if a.settings.PortMappingOff {
		rows = append(rows, a.portMappingRow)
	}
	return rows
}

func (a *App) clipboardRow(c *ui.Context) {
	macSettingRow(c, tr("共享剪贴板"), "", func() {
		on := !a.settings.ClipboardShareOff
		if macSwitch(c.Key("gen-clip"), &on).Label(tr("共享剪贴板")).Changed() {
			a.settings.ClipboardShareOff = !on
			a.saveSettings()
			if a.localHost != nil {
				a.localHost.SetClipboardSharing(on)
			}
		}
	})
}

// portMappingRow: see host.SetPortMapping.
func (a *App) portMappingRow(c *ui.Context) {
	macSettingRow(c, tr("自动端口映射（UPnP / NAT-PMP）"), "", func() {
		on := !a.settings.PortMappingOff
		if macSwitch(c.Key("gen-portmap"), &on).Label(tr("自动端口映射（UPnP / NAT-PMP）")).Changed() {
			a.settings.PortMappingOff = !on
			a.saveSettings()
			if a.localHost != nil {
				a.localHost.SetPortMapping(on)
			}
		}
	})
}

// micRows set up what the phone's microphone (说话) comes in as on this computer.
func (a *App) micRows() []func(*ui.Context) {
	if !platform.OfferMicrophone {
		return nil
	}
	return a.windowsMicRows()
}

// lanAskRow is for devices on none of this computer's accounts, on the same network or on one made
// by ZeroTier, EasyTier and the like. Off, the ones connected so are cut off.
func (a *App) lanAskRow(c *ui.Context) {
	macSettingRow(c, tr("局域网里的陌生设备可以请求连接"), tr("新设备首次连接时需在本机点击允许"), func() {
		on := !a.settings.LANAskOff
		if macSwitch(c.Key("gen-lanask"), &on).Label(tr("局域网里的陌生设备可以请求连接")).Changed() {
			a.settings.LANAskOff = !on
			a.saveSettings()
			if a.localHost != nil {
				a.localHost.SetLANAsking(on)
			}
		}
	})
}

// credsRow leads to the keys and passwords; open goes there.
func (a *App) credsRow(c *ui.Context, open func()) {
	macSettingRow(c, tr("密钥和密码"), tr("服务器密钥、记住的密码、解锁密码"), func() {
		if macButton(c.Key("prefs-ssh-creds"), tr("管理…"), false).Clicked() {
			open()
		}
	})
}

// hostControlRow is whether other devices may control this Mac: a switch like the others. Under its name
// is how that stands, in color when something is wrong, and beside it the one thing to do then (grant a
// permission, sign in to Tailscale).
func (a *App) hostControlRow(c *ui.Context) {
	t := c.Theme()
	sub, _ := a.selfStatus(c)
	col := t.TextMuted
	missing := a.hostPermsMissing()
	switch {
	case a.settings.HostOff:
		sub = tr("已关闭。这台 Mac 仍然可以去连别的电脑。")
	case a.localHost == nil && a.localHostErr != "":
		col = t.Danger
	case a.localHost != nil && len(missing) > 0:
		sub, col = fmt.Sprintf(tr("还差系统权限：%s"), strings.Join(missing, tr("、"))), t.Warning
	}
	title := tr("允许其他设备控制这台 Mac")
	ui.Row(c.Key("mac-status")).FillWidth().MinHeight(48).Padding(9, 16).Gap(14).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13.5)
			ui.Text(c, sub).FontSize(12).TextColor(col)
		})
		switch {
		case len(missing) > 0:
			if macButton(c.Key("mac-status-perm"), tr("去开启…"), true).Clicked() {
				a.triggerMissingPermissionsGuide()
			}
		case !a.tailnetSignedIn() && a.localHost != nil && !a.settings.HostOff:
			if macButton(c.Key("mac-status-signin"), tr("登录 Tailscale"), true).Clicked() {
				a.tailnetLogin(c)
			}
		}
		on := !a.settings.HostOff
		if macSwitch(c.Key("mac-status-sw"), &on).Label(title).Changed() {
			if on {
				a.setHostOff(false)
			} else {
				a.confirmHostOff()
			}
		}
	})
}

// renderPermsMissing has the reset and restart, for when macOS still says no after granting.
func (a *App) renderPermsMissing(c *ui.Context) {
	if len(a.hostPermsMissing()) > 0 {
		groupedCard(c, func() { a.renderMacPermSummary(c) })
	}
}

// setHostOff stops or starts other devices controlling this Mac, and keeps it.
func (a *App) setHostOff(off bool) {
	a.settings.HostOff = off
	a.applyKeepAwake()
	a.saveSettings()
	if off {
		a.stopEmbeddedHost()
	} else {
		a.startEmbeddedHost()
		a.keepHostUp()
	}
}

// confirmHostOff asks first: off, every phone and computer loses this Mac until it's on again.
func (a *App) confirmHostOff() { a.hostOffAsk = true }

// renderHostOffSheet is that question, in the app's own sheet like 添加电脑.
func (a *App) renderHostOffSheet(c *ui.Context) {
	macDialog(c, &a.hostOffAsk, tr("关闭后，其他设备不能控制这台 Mac"),
		tr("手机和其他电脑会断开，在你重新打开之前都连不上这台 Mac。这台 Mac 仍然可以去连别的电脑。"), func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("hostoff-cancel"), tr("取消"), false).Clicked() {
					a.hostOffAsk = false
				}
				if dangerButton(c, "hostoff-go", tr("关闭控制")) {
					a.hostOffAsk = false
					a.setHostOff(true)
				}
			})
		})
}

// Recheck on focus so system changes appear without restarting the app.
func (a *App) openAtLogin() bool {
	if a.loginItem == nil {
		on := false
		if a.win != nil { // a real app, not a test
			on = mygo.App.OpenAtLogin()
		}
		a.loginItem = &on
	}
	return *a.loginItem
}

// renderSSHServersCard lists the servers, to open, edit and add.
func (a *App) renderSSHServersCard(c *ui.Context) {
	prefsRows(c, append(a.sshServerRows(), a.addServerRow)...)
}

func (a *App) sshServerRows() []func(*ui.Context) {
	var rows []func(*ui.Context)
	for _, h := range a.sshHosts() {
		rows = append(rows, func(c *ui.Context) {
			sub := tr(h.Summary())
			if a.sshOpen(h.ID) {
				sub = tr("已连接") + " · " + tr(h.Summary())
			}
			macSettingRow(c, h.DisplayLabel(), sub, func() {
				if macButton(c.Key("adv-ssh-open-"+h.ID), tr("打开"), false).Clicked() {
					a.openSSH(h.ID)
				}
				if macButton(c.Key("adv-ssh-edit-"+h.ID), tr("编辑…"), false).Clicked() {
					a.editSSH(h.ID)
				}
			})
		})
	}
	return rows
}

func (a *App) addServerRow(c *ui.Context) {
	macSettingRow(c, tr("添加服务器"), tr("无需安装 SnowRemote：支持 SSH、VNC 或远程桌面"), func() {
		if macButton(c.Key("adv-ssh-add"), tr("添加…"), true).Clicked() {
			a.editSSH("")
		}
	})
}

func isDesktopOS() bool {
	switch runtime.GOOS {
	case "darwin", "windows", "linux":
		return true
	}
	return false
}

// thisComputerName is 这台 Mac on a Mac, 这台电脑 elsewhere.
func thisComputerName() string {
	if runtime.GOOS == "darwin" {
		return tr("这台 Mac")
	}
	return tr("这台电脑")
}

// macText is mac on a Mac, other elsewhere.
func macText(mac, other string) string {
	if runtime.GOOS == "darwin" {
		return mac
	}
	return other
}

// closeStaysText is the switch for what closing the window does, and its hint.
func closeStaysText() (title, hint string) {
	return closeStaysTextFor(runtime.GOOS, runtime.GOOS == "darwin" || runtime.GOOS == "windows")
}

func closeStaysTextFor(goos string, trayActive bool) (title, hint string) {
	switch goos {
	case "darwin":
		return tr("关闭窗口后留在菜单栏"), tr("关闭所有窗口后隐藏 Dock 图标，仍可远程控制。可从菜单栏重新打开或退出。")
	case "windows":
		return tr("关闭窗口后留在系统托盘"), tr("其他设备仍能控制这台电脑；要退出，点任务栏右下角图标里的退出")
	case "linux":
		if trayActive {
			return tr("关闭窗口后留在系统托盘"), tr("其他设备仍能控制这台电脑；要退出，点托盘图标里的退出或在设置中退出")
		}
	}
	return tr("关闭窗口时最小化"), tr("其他设备仍能控制这台电脑；要退出，按 Ctrl+Q 或在设置中退出")
}
