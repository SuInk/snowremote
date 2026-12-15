package uiapp

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"
)

// MARK: - Simple, as UU 远程 is
//
// A Mac lets in the devices on its account as soon as it is signed in: there is no switch to share
// it. Settings has two pages:
//   - 这台 Mac: one card saying whether other devices can control it (and the permission or sign-in
//     it still needs), three switches (允许同账号设备控制, 开机时打开, 保持唤醒); 高级 folds away the
//     gateway, SSH servers, language, updates and the rest.
//   - 账号: the profile and the ways to sign in; 高级 folds away the sign-in history and the password.
// 清晰度 and the clipboard are in a remote window's ⋯ menu, where they're changed while connected.

// keepHostUp starts this computer's host again when it isn't running (the port was taken at launch,
// say), so nothing has to be switched on for the account's devices to come in.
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

// applyHostAccess hands the 安全 switches to the host.
func (a *App) applyHostAccess() {
	if a.localHost != nil {
		a.localHost.SetAccess(!a.settings.AccountControlOff, false)
	}
}

// applyKeepAwake keeps this Mac from sleeping on its own while it is plugged in (caffeinate -s), so
// the account's devices can reach it; the display still sleeps. It ends with the app.
func (a *App) applyKeepAwake() {
	if runtime.GOOS != "darwin" || a.simulateMobile {
		return
	}
	want := !a.settings.KeepAwakeOff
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

// renderMacThisMacPrefs is 设置 › 这台 Mac: whether the account's devices can come in, said in one
// card, then the three switches; everything else folds away under 高级.
func (a *App) renderMacThisMacPrefs(c *ui.Context) {
	t := c.Theme()
	a.renderMacStatusCard(c)
	groupedCard(c, func() {
		macSettingRow(c, tr("允许同账号设备控制这台 Mac"), tr("登录同一账号的电脑和手机，不用配对码就能连接。"), func() {
			on := !a.settings.AccountControlOff
			if ui.Switch(c.Key("sec-account"), &on).Label(tr("允许同账号设备控制这台 Mac")).Changed() {
				a.settings.AccountControlOff = !on
				a.saveSettings()
				a.applyHostAccess()
			}
		})
		if runtime.GOOS != "darwin" || a.simulateMobile {
			return
		}
		macRowDivider(c)
		macSettingRow(c, tr("开机时打开"), tr("登录这台 Mac 时自动打开 AnyRemote。"), func() {
			on := a.openAtLogin()
			if ui.Switch(c.Key("gen-login"), &on).Label(tr("开机时打开")).Changed() {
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
			if ui.Switch(c.Key("gen-awake"), &on).Label(tr("保持唤醒")).Changed() {
				a.settings.KeepAwakeOff = !on
				a.saveSettings()
				a.applyKeepAwake()
			}
		})
	})
	a.renderMacAdvanced(c)
	ui.Text(c, "AnyRemote "+shownVersion()).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center).FillWidth()
}

// renderMacStatusCard is the top of 设置 › 这台 Mac: one line on whether other devices can control
// this Mac, and the one thing to do when they can't (grant a permission, sign in).
func (a *App) renderMacStatusCard(c *ui.Context) {
	t := c.Theme()
	sub, col := a.selfStatus(c)
	missing := a.hostPermsMissing()
	title, sym, ic := tr("其他设备可以控制这台 Mac"), "checkmark.circle.fill", svgCheck
	switch {
	case a.localHost == nil && a.localHostErr != "":
		title, sym, ic = tr("这台 Mac 现在不能被连接"), "exclamationmark.triangle.fill", svgShield
	case a.localHost == nil:
		title, sym, ic = tr("正在启动…"), "clock", svgShield
	case len(missing) > 0:
		title, sym, ic = tr("还差系统权限"), "exclamationmark.triangle.fill", svgShield
		sub, col = tr("打开后，其他设备才能看到和操作这台 Mac：")+strings.Join(missing, tr("、")), t.Warning
	case a.settings.AccountControlOff:
		title, sym, ic = tr("不接受连接"), "minus.circle.fill", svgShield
		sub, col = tr("下面的“允许同账号设备控制这台 Mac”已关闭"), t.TextMuted
	case !a.signedIn():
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
					if a.permScreenOK {
						a.triggerPermissionGuide(permissionflow.Accessibility)
					} else {
						a.triggerPermissionGuide(permissionflow.ScreenRecording)
					}
				}
			case !a.signedIn() && a.localHost != nil:
				if macButton(c.Key("mac-status-signin"), tr("登录…"), true).Clicked() {
					a.openSignIn()
				}
			}
		})
	})
	// Granted, yet macOS still says no: the reset and restart are here, out of the way.
	if len(missing) > 0 && a.foldHeaderClosed(c, "perm-trouble", tr("开了还是不行？")) {
		groupedCard(c, func() { a.renderMacPermSummary(c) })
	}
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

// renderMacAdvanced is 高级, folded at the foot of 设置 › 这台 Mac: the gateway, SSH servers, UU 远程,
// the passwords kept for unlocking, the language and updates.
func (a *App) renderMacAdvanced(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		if !a.foldHeaderClosed(c, "prefs-advanced", tr("高级")) {
			return
		}
		a.renderMacAdvancedGateway(c)
		a.renderTailnetSection(c)
		a.renderUUSection(c)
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
		if len(a.authStore.ListSavedUnlockHosts()) > 0 {
			a.renderSavedUnlockVaultSection(c)
		}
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

// usingDefaultRelay: no gateway of one's own is set, so the built-in one is used, with the account.
func (a *App) usingDefaultRelay() bool {
	u := strings.TrimSpace(a.settings.RelayURL)
	return DefaultRelayURL != "" && (u == "" || u == DefaultRelayURL)
}

// relayLabel names the gateway in use: 内置网关, or the host of one's own.
func (a *App) relayLabel() string {
	if a.usingDefaultRelay() {
		return tr("内置网关")
	}
	return relayDisplayHost(a.settings.RelayURL)
}

// renderMacAdvancedGateway is 网关 in 设置 › 高级: on by default through the built-in gateway, which
// takes the account's sign-in, so there is nothing to fill in; one's own gateway is optional.
func (a *App) renderMacAdvancedGateway(c *ui.Context) {
	t := c.Theme()
	on := a.hostRelayURL() != ""
	note, col := "", t.TextMuted
	if a.localHost != nil && on {
		online, _, relayErr := a.localHost.RelayStatus()
		switch {
		case online:
			note, col = tr("已连上"), t.Success
		case a.localHost.RelayAwaitingApproval():
			note, col = tr("等待网关管理员批准"), t.Warning
		case a.usingDefaultRelay() && !a.signedIn():
			note, col = tr("登录账号后可用"), t.Warning
		case relayErr != "":
			note, col = gatewayErrorMessage(relayErr), t.Danger
		default:
			note, col = tr("正在连接…"), t.Warning
		}
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("网关"), "")
		groupedCard(c, func() {
			macSettingRow(c, tr("不在同一网络也能连"), tr("经网关转发，内容端到端加密。"), func() {
				sw := on
				if ui.Switch(c.Key("host-relay-sw"), &sw).Label(tr("不在同一网络也能连")).Changed() {
					if sw && strings.TrimSpace(a.settings.RelayURL) == "" {
						if DefaultRelayURL == "" {
							a.page = navGateway
							return
						}
						a.settings.RelayURL = DefaultRelayURL
					}
					a.settings.HostRelayOff = !sw
					a.applyHostRelay()
				}
			})
			macRowDivider(c)
			b := ui.ButtonBase(c.Key("pref-gateway")).FillWidth().Label(tr("网关"))
			b.Children(func() {
				sub := a.relayLabel()
				if a.usingDefaultRelay() {
					sub = tr("内置网关 · 登录账号即可，不用填令牌")
				}
				a.deviceRowBody(c, "globe", svgNetwork, tr("网关"), sub, func() {
					if note != "" {
						statusDot(c, col)
						ui.Text(c, note).FontSize(11.5).TextColor(col).SingleLine().Shrink(1).MinWidth(0).MaxWidth(220)
					}
					sf(c, "chevron.right", svgChevronRight, 13).Color(t.TextMuted)
				})
			})
			if b.Clicked() {
				a.page = navGateway
				a.refreshGateway()
			}
			if a.localHost != nil && on && a.localHost.RelayAwaitingApproval() {
				macRowDivider(c)
				ui.Column(c).FillWidth().Padding(8, 12, 10, 12).Gap(4).Children(func() {
					ui.Text(c, tr("请管理员在网关控制台的「待批准」里核对这台电脑的设备 ID：")).FontSize(11.5).TextColor(t.TextMuted)
					ui.Text(c, a.localHost.HostInfo().HostID).Font("monospace").FontSize(12).Selectable()
				})
			}
			if a.localHost != nil {
				macRowDivider(c)
				a.renderMacAddrRow(c)
			}
		})
		ui.Text(c, tr("默认用内置网关：同一账号的设备在哪都能连上，不用填地址和令牌。自建网关可在「网关」里改。")).FontSize(11.5).TextColor(t.TextMuted).Padding(0, 4)
	})
}
