package uiapp

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
// A Mac lets in the devices on its Tailscale account (and the ones paired before): there is no switch
// to share it. Settings is one card saying whether other devices can control it (and the permission it
// still needs), then three rows — 账号 (Tailscale and WireGuard), 凭证, 通用 — each opening its page; 通用 has the two
// switches (开机时打开, 保持唤醒) and 高级 (SSH servers, language, updates and the rest).
// 清晰度 and the clipboard are in a remote window's ⋯ menu, where they're changed while connected.

// keepHostUp starts this computer's host again when it isn't running (the port was taken at launch,
// say), so nothing has to be switched on for other devices to come in.
func (a *App) keepHostUp() {
	a.hostKeep = true
	go func() {
		for range time.Tick(15 * time.Second) {
			a.runUI(func() {
				if a.hostKeep && a.localHost == nil {
					a.startEmbeddedHost()
				}
			})
		}
	}()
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
			cmd := exec.Command(path, "--what=sleep:idle", "--who=AnyRemote", "--why="+tr("保持唤醒"), "--mode=block",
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

// renderMacThisMacPrefs is 设置. Its pages, by prefsSub, each about one thing, are grouped by who
// controls whom (prefsGroups). With the sidebar, which lists them, 设置 opens on 通用; the phone layout has a
// page of its own listing them (renderPhonePrefs).
func (a *App) renderMacThisMacPrefs(c *ui.Context) {
	sub := a.prefsSub
	if _, ok := prefsSubTitles()[sub]; !ok {
		sub = ""
	}
	if sub == "" && !a.desktop {
		a.renderPhonePrefs(c)
		return
	}
	if sub == "" {
		sub = "general"
	}
	// The sidebar lists the pages while 设置 is open, so no back link here; the phone layout has its
	// title and back in the bar.
	if a.desktop {
		ui.Text(c, prefsSubTitles()[sub]).FontSize(26).FontWeight(700).Padding(0, 2)
	}
	switch sub {
	case "general":
		if isDesktopOS() && !a.simulateMobile {
			prefsSection(c, tr("启动和关闭"), func() { a.renderStartupSwitches(c) })
		}
		if isDesktopOS() && !a.simulateMobile {
			prefsSection(c, tr("通知"), func() { a.renderAnnounceSwitch(c) })
		}
		a.renderMacGeneralPrefs(c)
	case "host":
		if a.desktop { // above its row in the phone layout
			a.renderMacStatusCard(c)
		}
		if isDesktopOS() && !a.simulateMobile {
			a.renderHostSwitches(c)
		}
		if a.localHost != nil {
			groupedCard(c, func() { a.renderMacAddrRow(c) })
		}
	case "control":
		a.renderControlPrefs(c)
		prefsSection(c, tr("服务器"), func() { a.renderSSHServersCard(c) })
	case "creds":
		groupedCard(c, func() {
			macSettingRow(c, tr("密钥和密码"), tr("登录服务器用的密钥、记住的密码、信任的服务器，和解锁电脑用的登录密码。"), func() {
				if macButton(c.Key("prefs-ssh-creds"), tr("打开…"), false).Clicked() {
					a.openSSHCreds()
				}
			})
		})
	case "connlog":
		a.renderConnectionLog(c)
	case "tailscale":
		a.renderTailnetSection(c, "")
	case "wireguard":
		a.renderWireGuardSection(c)
	}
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
		b := ui.ButtonBase(c.Key(key)).FillWidth().MinHeight(44).Padding(8, 12).Gap(12).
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
	a.renderMacStatusCard(c)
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
			})
		}
		if g.title == "" {
			card()
		} else {
			prefsSection(c, g.title, card)
		}
	}
	ui.Text(c, "AnyRemote "+shownVersion()).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center).FillWidth()
}

// renderControlPrefs is how other computers are shown and heard here.
func (a *App) renderControlPrefs(c *ui.Context) {
	groupedCard(c, func() {
		macSettingRow(c, tr("播放电脑的声音"), tr("看别的电脑时，把它的声音也放出来。"), func() {
			on := !a.settings.SoundOff
			if macSwitch(c.Key("gen-sound"), &on).Label(tr("播放电脑的声音")).Changed() {
				a.settings.SoundOff = !on
				a.saveSettings()
				a.syncAudio()
			}
		})
		if a.desktop {
			return // 画质 is in a remote window's ⋯ menu there
		}
		macRowDivider(c)
		macSettingRow(c, tr("画质"), "", func() {
			presets, sel := []qualityPreset{qualityAuto, qualityDataSaver, qualityHD60}, 0
			for i, p := range presets {
				if a.settings.Preset == p {
					sel = i
				}
			}
			if i := macSelect(c, "pref-quality", []string{tr("自动"), tr("省流量"), tr("高清")}, sel, 120); i >= 0 {
				a.settings.Preset = presets[i]
				a.saveSettings()
				a.pushStreamSettings()
			}
		})
	})
}

// prefsSubTitles names 设置's own pages, by prefsSub.
func prefsSubTitles() map[string]string {
	return map[string]string{"general": tr("通用"), "host": tr("权限和共享"), "control": tr("声音和服务器"),
		"tailscale": "Tailscale", "wireguard": "WireGuard", "creds": tr("凭证"), "connlog": tr("连接记录")}
}

// prefsGroup is a titled run of 设置's pages.
type prefsGroup struct {
	title string
	keys  []string
}

// prefsGroups is how the pages are listed, in the sidebar and in the phone layout alike: the app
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

// renderStartupSwitches is 开机时打开 and what closing the window does.
func (a *App) renderStartupSwitches(c *ui.Context) {
	groupedCard(c, func() {
		macSettingRow(c, tr("开机时打开"), openAtLoginHint(), func() {
			on := a.openAtLogin()
			if macSwitch(c.Key("gen-login"), &on).Label(tr("开机时打开")).Changed() {
				if a.win != nil { // a real app, not a test
					if err := mygo.App.SetOpenAtLogin(on); err != nil {
						c.Toast(err.Error())
					}
				}
				a.loginItem = &on
				a.settings.LoginItemSet = true
				a.saveSettings()
			}
		})
		macRowDivider(c)
		stay, hint := closeStaysText()
		macSettingRow(c, stay, hint, func() {
			on := !a.settings.QuitOnClose
			if macSwitch(c.Key("gen-stay"), &on).Label(stay).Changed() {
				a.settings.QuitOnClose = !on
				a.saveSettings()
			}
		})
	})
}

// renderAnnounceSwitch is 有公告时通知: about the app, not about who controls this Mac.
func (a *App) renderAnnounceSwitch(c *ui.Context) {
	groupedCard(c, func() {
		macSettingRow(c, tr("有公告时通知"), tr("AnyRemote 发布重要公告时，在通知中心提示一下。关闭后公告仍显示在窗口里。"), func() {
			on := !a.settings.AnnounceNotifyOff
			if macSwitch(c.Key("gen-announce"), &on).Label(tr("有公告时通知")).Changed() {
				a.settings.AnnounceNotifyOff = !on
				a.saveSettings()
			}
		})
	})
}

// Only a local settings click opens Apple's Installer. A remote microphone
// request can report a missing device but can never trigger installation.
func renderMacMicrophone(c *ui.Context) {
	label := tr("安装插件…")
	hint := tr("把手机原音送到 Mac 上的语音应用。首次安装需要管理员授权并重启 Mac。")
	if _, err := os.Stat("/Library/Audio/Plug-Ins/HAL/AnyRemoteMic.driver/Contents/MacOS/AnyRemoteMic"); err == nil {
		label = tr("重新安装…")
		hint = tr("已安装。重启 Mac 后，在语音应用中选择 AnyRemote Mic 作为麦克风。")
	}
	macSettingRow(c, "AnyRemote Mic", hint, func() {
		if !macButton(c.Key("host-install-mic"), label, false).Clicked() {
			return
		}
		bundle := viewerBundle()
		pkg := filepath.Join(bundle, "Contents", "Resources", "AnyRemoteMic.pkg")
		if info, err := os.Stat(pkg); bundle == "" || err != nil || !info.Mode().IsRegular() {
			c.Toast(tr("找不到内置麦克风插件，请使用完整的 AnyRemote.app。"))
			return
		}
		if err := exec.Command("/usr/bin/open", "-b", "com.apple.installer", pkg).Run(); err != nil {
			c.Toast(tr("无法打开 macOS 安装器。"))
		}
	})
}

// renderHostSwitches is what this Mac does for the devices controlling it: 保持唤醒, 通知,
// 共享剪贴板 and 允许局域网设备请求连接.
func (a *App) renderHostSwitches(c *ui.Context) {
	groupedCard(c, func() {
		macSettingRow(c, tr("保持唤醒"), tr("不自动睡眠，免得连不上；屏幕照常关闭。笔记本没接电源、电量低于 20% 时允许睡眠。"), func() {
			on := !a.settings.KeepAwakeOff
			if macSwitch(c.Key("gen-awake"), &on).Label(tr("保持唤醒")).Changed() {
				a.settings.KeepAwakeOff = !on
				a.saveSettings()
				a.applyKeepAwake()
			}
		})
		if runtime.GOOS == "darwin" && a.hasBattery && !a.settings.KeepAwakeOff {
			macRowDivider(c)
			macSettingRow(c, tr("合盖也保持唤醒"), a.lidSubtitle(), func() {
				on := a.settings.LidAwake || a.lidAsking
				if macSwitch(c.Key("gen-lid"), &on).Label(tr("合盖也保持唤醒")).Changed() {
					a.setLidAwake(!a.settings.LidAwake)
				}
			})
		}
		macRowDivider(c)
		macSettingRow(c, tr("有设备连上时通知"), tr("手机或别的电脑连上这台 Mac 时，在通知中心提示一下。"), func() {
			on := !a.settings.ConnectNotifyOff
			if macSwitch(c.Key("gen-notify"), &on).Label(tr("有设备连上时通知")).Changed() {
				a.settings.ConnectNotifyOff = !on
				a.saveSettings()
			}
		})
		if runtime.GOOS == "darwin" {
			macRowDivider(c)
			renderMacMicrophone(c)
		} else if runtime.GOOS == "windows" {
			a.renderWindowsMic(c)
		}
		macRowDivider(c)
		macSettingRow(c, tr("共享剪贴板"), tr("已连接的手机可以拿到这台 Mac 复制的文字，也可以把文字粘贴过来。"), func() {
			on := !a.settings.ClipboardShareOff
			if macSwitch(c.Key("gen-clip"), &on).Label(tr("共享剪贴板")).Changed() {
				a.settings.ClipboardShareOff = !on
				a.saveSettings()
				if a.localHost != nil {
					a.localHost.SetClipboardSharing(on)
				}
			}
		})
		macRowDivider(c)
		macSettingRow(c, tr("允许局域网设备请求连接"), tr("同一局域网里没登录你账号的设备可以请求控制这台电脑，每台第一次都要你在这里点允许。关闭后，这样连上的设备会断开。"), func() {
			on := !a.settings.LANAskOff
			if macSwitch(c.Key("gen-lanask"), &on).Label(tr("允许局域网设备请求连接")).Changed() {
				a.settings.LANAskOff = !on
				a.saveSettings()
				if a.localHost != nil {
					a.localHost.SetLANAsking(on)
				}
			}
		})
	})
}

// renderMacStatusCard is the top of 设置 › 这台 Mac: one line on whether other devices can control
// this Mac, and the one thing to do when they can't (grant a permission, sign in to Tailscale).
func (a *App) renderMacStatusCard(c *ui.Context) {
	t := c.Theme()
	sub, col := a.selfStatus(c)
	missing := a.hostPermsMissing()
	title, sym, ic := tr("其他设备可以控制这台 Mac"), "checkmark.circle.fill", svgCheck
	switch {
	case a.settings.HostOff:
		title, sym, ic = tr("其他设备不能控制这台 Mac"), "pause.circle.fill", svgShield
		sub, col = tr("已关闭。这台 Mac 仍然可以去连别的电脑。"), t.TextMuted
	case a.localHost == nil && a.localHostErr != "":
		title, sym, ic = tr("这台 Mac 现在不能被连接"), "exclamationmark.triangle.fill", svgShield
	case a.localHost == nil:
		title, sym, ic = tr("正在启动…"), "clock", svgShield
	case len(missing) > 0:
		title, sym, ic = tr("还差系统权限"), "exclamationmark.triangle.fill", svgShield
		sub, col = tr("打开后，其他设备才能看到和操作这台 Mac：")+strings.Join(missing, tr("、")), t.Warning
	case !a.signedIn() && !a.tailnetSignedIn():
		title, sym, ic = tr("还没登录账号"), "person.crop.circle", svgUser
	}
	groupedCard(c, func() {
		ui.Row(c.Key("mac-status")).FillWidth().MinHeight(56).Padding(10, 12).Gap(12).AlignItems(ui.Center).Children(func() {
			sf(c, sym, ic, 22).Color(col)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(13.5).FontWeight(600)
				ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted)
			})
			switch {
			case len(missing) > 0:
				if macButton(c.Key("mac-status-perm"), tr("去开启…"), true).Clicked() {
					a.triggerMissingPermissionsGuide()
				}
			case !a.signedIn() && !a.tailnetSignedIn() && a.localHost != nil && !a.settings.HostOff:
				if macButton(c.Key("mac-status-signin"), tr("登录…"), true).Clicked() {
					a.openSignIn()
				}
			}
			on := !a.settings.HostOff
			if macSwitch(c.Key("mac-status-sw"), &on).Label(tr("允许其他设备控制这台 Mac")).Changed() {
				if on {
					a.setHostOff(false)
				} else {
					a.confirmHostOff()
				}
			}
		})
	})
	// Granted, yet macOS still says no: the reset and restart are here, out of the way.
	if len(missing) > 0 && a.foldHeaderClosed(c, "perm-trouble", tr("开了还是不行？")) {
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

// openAtLogin asks macOS once whether AnyRemote opens at login; the switch keeps it after that.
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

// renderSSHServersCard lists the SSH servers, to open, edit and add.
func (a *App) renderSSHServersCard(c *ui.Context) {
	groupedCard(c, func() {
		hosts := a.sshHosts()
		for i, h := range hosts {
			h := h
			if i > 0 {
				macRowDivider(c)
			}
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
		}
		if len(hosts) > 0 {
			macRowDivider(c)
		}
		macSettingRow(c, tr("添加服务器"), tr("没装 AnyRemote 的电脑和服务器：SSH 打开终端，VNC 和 RDP 看整个桌面。"), func() {
			if macButton(c.Key("adv-ssh-add"), tr("添加…"), false).Clicked() {
				a.editSSH("")
			}
		})
	})
}

// foldHeaderClosed is a heading that starts folded ("› 高级"); it reports whether it is open.
func (a *App) foldHeaderClosed(c *ui.Context, key, title string) bool {
	t := c.Theme()
	open := a.sideFolded["open:"+key]
	b := ui.ButtonBase(c.Key("fold-"+key)).AlignSelf(ui.Start).Padding(2, 2).Gap(6).AlignItems(ui.Center).Label(title).FocusRing(false)
	b.Children(func() {
		chev, ic := "chevron.right", svgChevronRight
		if open {
			chev, ic = "chevron.down", svgChevronDown
		}
		sf(c, chev, ic, 10).Color(t.TextMuted)
		ui.Text(c, title).FontSize(13).FontWeight(600)
	})
	if b.Clicked() {
		a.toggleFold("open:" + key)
		open = !open
	}
	return open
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
	switch runtime.GOOS {
	case "darwin":
		return tr("关闭窗口后留在菜单栏"), tr("关闭窗口只是收起来，其他设备仍能控制这台 Mac。要完全退出，点菜单栏图标里的退出。")
	case "windows":
		return tr("关闭窗口后留在系统托盘"), tr("关闭窗口只是收起来，其他设备仍能控制这台电脑。要完全退出，点任务栏右下角图标里的退出。")
	}
	return tr("关闭窗口时最小化"), tr("关闭窗口只是最小化，其他设备仍能控制这台电脑。要完全退出，按 Ctrl+Q。")
}

func openAtLoginHint() string {
	if runtime.GOOS == "darwin" {
		return tr("登录这台 Mac 时自动打开 AnyRemote。")
	}
	return tr("登录这台电脑时自动打开 AnyRemote。")
}
