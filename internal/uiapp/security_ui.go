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
	"github.com/egoist/mygo/plugins/permissionflow"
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

// applyKeepAwake keeps this Mac from sleeping on its own while it is plugged in (caffeinate -s), so
// other devices can reach it; the display still sleeps. It ends with the app.
func (a *App) applyKeepAwake() {
	if a.simulateMobile {
		return
	}
	want := !a.settings.KeepAwakeOff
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
	cmd := exec.Command("/usr/bin/caffeinate", "-s", "-w", strconv.Itoa(os.Getpid()))
	if cmd.Start() == nil {
		a.awakeCmd = cmd
	}
}

// renderMacThisMacPrefs is 设置, as on the phone: whether other devices can come in, the one
// sign-in row, then 远程连接 (Tailscale first, WireGuard after, each opening its page), the
// switches used most (这台 Mac, 远程控制) on the page itself, and 凭证, 连接记录, 高级.
func (a *App) renderMacThisMacPrefs(c *ui.Context) {
	t := c.Theme()
	// The sidebar lists 设置's pages while it is open, so no back link here; the phone layout has its
	// title and back in the bar.
	title := func(name string) {
		if a.desktop {
			ui.Text(c, name).FontSize(26).FontWeight(700).Padding(0, 2)
		}
	}
	if name, ok := prefsSubTitles()[a.prefsSub]; ok {
		title(name)
		switch a.prefsSub {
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
		case "advanced":
			a.renderMacAdvanced(c)
		}
		return
	}
	title(tr("设置"))
	a.renderAccountGroup(c)
	a.renderMacStatusCard(c)
	if !a.desktop && a.localHost != nil {
		groupedCard(c, func() {
			b := ui.ButtonBase(c.Key("prefs-phones")).FillWidth().MinHeight(44).Padding(8, 12).Gap(12).
				AlignItems(ui.Center).Label(tr("手机和当前连接")).FocusRing(false)
			b.Children(func() {
				ui.Text(c, tr("手机和当前连接")).FontSize(13).Grow(1)
				ui.Text(c, fmt.Sprint(len(a.myPhones()))).FontSize(12.5).TextColor(t.TextMuted)
				sf(c, "chevron.right", svgChevronRight, 10).Color(t.TextMuted)
			})
			if b.Clicked() {
				a.page = navHostSharing
			}
		})
	}

	navRows := func(keyPrefix string, rows []struct{ key, title, value string }) {
		groupedCard(c, func() {
			for i, r := range rows {
				r := r
				if i > 0 {
					macRowDivider(c)
				}
				b := ui.ButtonBase(c.Key(keyPrefix+r.key)).FillWidth().MinHeight(44).Padding(8, 12).Gap(12).
					AlignItems(ui.Center).Label(r.title).FocusRing(false)
				b.Children(func() {
					ui.Text(c, r.title).FontSize(13).Grow(1)
					if r.value != "" {
						ui.Text(c, r.value).FontSize(12.5).TextColor(t.TextMuted)
					}
					sf(c, "chevron.right", svgChevronRight, 10).Color(t.TextMuted)
				})
				if b.Clicked() {
					a.prefsSub = r.key
				}
			}
		})
	}

	// 远程连接: Tailscale is what reaches the computers from anywhere, so it comes first.
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("远程连接"), "")
		navRows("prefs-row-", []struct{ key, title, value string }{
			{"tailscale", "Tailscale", a.tailscaleSummary()},
			{"wireguard", tr("自己的 WireGuard 网络"), a.wireguardSummary()},
		})
	})

	if isDesktopOS() && !a.simulateMobile {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			sectionHeader(c, thisComputerName(), "")
			a.renderMacSwitches(c)
		})
	}

	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("远程控制"), "")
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
				return // in a remote window's ⋯ menu there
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
	})

	navRows("prefs-row-", []struct{ key, title, value string }{
		{"creds", tr("凭证"), ""},
		{"connlog", tr("连接记录"), a.connLogSummary()},
		{"advanced", tr("高级"), ""},
	})
	ui.Text(c, "AnyRemote "+shownVersion()).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center).FillWidth()
}

// prefsSubTitles names 设置's own pages, by prefsSub.
func prefsSubTitles() map[string]string {
	return map[string]string{"creds": tr("凭证"), "connlog": tr("连接记录"), "tailscale": "Tailscale",
		"wireguard": "WireGuard", "advanced": tr("高级")}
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

// renderMacSwitches is 开机时打开, 保持唤醒 and 共享剪贴板.
func (a *App) renderMacSwitches(c *ui.Context) {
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
			}
		})
		macRowDivider(c)
		macSettingRow(c, tr("保持唤醒"), tr("接着电源时不自动睡眠，免得连不上；屏幕照常关闭。"), func() {
			on := !a.settings.KeepAwakeOff
			if macSwitch(c.Key("gen-awake"), &on).Label(tr("保持唤醒")).Changed() {
				a.settings.KeepAwakeOff = !on
				a.saveSettings()
				a.applyKeepAwake()
			}
		})
		macRowDivider(c)
		macSettingRow(c, tr("有设备连上时通知"), tr("手机或别的电脑连上这台 Mac 时，在通知中心提示一下。"), func() {
			on := !a.settings.ConnectNotifyOff
			if macSwitch(c.Key("gen-notify"), &on).Label(tr("有设备连上时通知")).Changed() {
				a.settings.ConnectNotifyOff = !on
				a.saveSettings()
			}
		})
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
	case !a.tailnetSignedIn():
		title, sym, ic = tr("还没登录 Tailscale"), "person.crop.circle", svgUser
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
					if a.permScreenOK {
						a.triggerPermissionGuide(permissionflow.Accessibility)
					} else {
						a.triggerPermissionGuide(permissionflow.ScreenRecording)
					}
				}
			case !a.tailnetSignedIn() && a.localHost != nil && !a.settings.HostOff:
				if macButton(c.Key("mac-status-signin"), tr("登录…"), true).Clicked() {
					a.tailnetLogin(c)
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

// renderMacAdvanced is 高级, folded at the foot of 设置 › 这台 Mac: this Mac's addresses, SSH servers,
// the passwords kept for unlocking, the language and updates.
func (a *App) renderMacAdvanced(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		if a.localHost != nil {
			groupedCard(c, func() { a.renderMacAddrRow(c) })
		}
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			sectionHeader(c, tr("SSH 服务器"), "")
			groupedCard(c, func() {
				hosts := a.sshHosts()
				for i, h := range hosts {
					h := h
					if i > 0 {
						macRowDivider(c)
					}
					sub := "SSH · " + h.Target()
					if a.sshOpen(h.ID) {
						sub = tr("已连接") + " · " + h.Target()
					}
					macSettingRow(c, h.Label(), sub, func() {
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
				macSettingRow(c, tr("添加 SSH 服务器"), tr("没装 AnyRemote 的服务器，用 SSH 打开它的终端。"), func() {
					if macButton(c.Key("adv-ssh-add"), tr("添加…"), false).Clicked() {
						a.editSSH("")
					}
				})
			})
		})
		a.renderMacGeneralPrefs(c)
		_ = t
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

func openAtLoginHint() string {
	if runtime.GOOS == "darwin" {
		return tr("登录这台 Mac 时自动打开 AnyRemote。")
	}
	return tr("登录这台电脑时自动打开 AnyRemote。")
}
