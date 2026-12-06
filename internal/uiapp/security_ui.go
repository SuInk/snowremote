package uiapp

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// MARK: - Simple, as UU 远程 is
//
// A Mac lets in the devices on its account as soon as it is signed in: there is no switch to share
// it. Settings has three pages:
//   - 通用: open at login, keep awake, language, version and updates; 高级 folds away the gateway,
//     SSH servers and the rest.
//   - 安全: 允许同账号设备控制这台电脑 (on) and 允许他人用配对码协助 (off; the code shows once on).
//   - 账号: the sign-in, or the profile, devices and sign-ins.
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
		a.localHost.SetAccess(!a.settings.AccountControlOff, a.settings.PairingOn)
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

// renderMacSecurityPrefs is 设置 › 安全.
func (a *App) renderMacSecurityPrefs(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		groupedCard(c, func() {
			macSettingRow(c, tr("允许同账号设备控制这台电脑"), tr("登录同一账号的电脑和手机，连接时不用配对码，也不用在这里点允许。"), func() {
				on := !a.settings.AccountControlOff
				if ui.Switch(c.Key("sec-account"), &on).Label(tr("允许同账号设备控制这台电脑")).Changed() {
					a.settings.AccountControlOff = !on
					a.saveSettings()
					a.applyHostAccess()
				}
			})
			macRowDivider(c)
			macSettingRow(c, tr("允许他人用配对码协助"), tr("打开后，别人输入这台电脑的地址和配对码就能控制它。用完记得关掉。"), func() {
				on := a.settings.PairingOn
				if ui.Switch(c.Key("sec-pairing"), &on).Label(tr("允许他人用配对码协助")).Changed() {
					a.settings.PairingOn = on
					a.saveSettings()
					a.applyHostAccess()
				}
			})
			if a.settings.PairingOn && a.localHost != nil {
				ui.Divider(c).Margin(0, 12, 0, 12)
				a.renderMacPairBody(c)
			}
		})
		if a.localHost == nil && a.localHostErr != "" {
			ui.Text(c, a.localHostErr).FontSize(12).TextColor(t.Danger).Padding(0, 4)
		}
	})

	if a.localHost != nil && len(a.localHost.TrustedPeers()) > 0 {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			sectionHeader(c, tr("用配对码连过的设备"), "")
			a.renderMacPhones(c)
			ui.Text(c, tr("这些设备以后不用配对码也能连接；不认识的请移除。")).FontSize(11.5).TextColor(t.TextMuted).Padding(0, 4)
		})
	}

	if runtime.GOOS == "darwin" && !a.simulateMobile {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			sectionHeader(c, tr("系统权限"), "")
			groupedCard(c, func() { a.renderMacPermSummary(c) })
		})
	}
}

// renderMacGeneralSwitches is 开机自启 and 保持唤醒, atop 设置 › 通用.
func (a *App) renderMacGeneralSwitches(c *ui.Context) {
	if runtime.GOOS != "darwin" || a.simulateMobile {
		return
	}
	groupedCard(c, func() {
		macSettingRow(c, tr("开机时打开"), tr("登录这台 Mac 时自动打开 AnyRemote，你的其他设备随时能连上。"), func() {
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

// renderMacAdvanced is 高级, folded at the foot of 设置 › 通用: the gateway, SSH servers, UU 远程 and
// the passwords kept for unlocking.
func (a *App) renderMacAdvanced(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		if !a.foldHeaderClosed(c, "prefs-advanced", tr("高级")) {
			return
		}
		a.renderMacAdvancedGateway(c)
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

// renderMacAssistPage is 帮别人远程协助: connect to another computer by its address; the person
// there turns on 允许他人用配对码协助 and reads out the address and code.
func (a *App) renderMacAssistPage(c *ui.Context) {
	t := c.Theme()
	macPage(c, func() {
		groupedCard(c, func() {
			ui.Column(c).FillWidth().Padding(14, 16, 16, 16).Gap(12).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					ui.Text(c, tr("帮别人远程协助")).FontSize(15).FontWeight(600)
					ui.Text(c, tr("请对方打开 AnyRemote 的「设置 › 安全 › 允许他人用配对码协助」，把地址和配对码告诉你。")).FontSize(12).TextColor(t.TextMuted)
				})
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, tr("对方的地址")).FontSize(12).TextColor(t.TextMuted)
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						in := macField(c, ui.TextInput(c.Key("assist-ep"), &a.endpointInput).
							Autocorrect(false).Capitalize(ui.CapitalizeNone).Font("monospace").
							Placeholder("192.168.1.20").Label(tr("对方的地址"))).Height(30).Width(260)
						ep := strings.TrimSpace(a.endpointInput)
						if (macButton(c.Key("assist-go"), tr("连接"), ep != "").Clicked() || in.Submitted()) && ep != "" {
							a.selectedHostID = ep
							a.pinInput = ""
							a.connectToEndpoint(ep, "")
							a.page = navWindows
						}
					})
				})
				if macLink(c, "assist-nearby", tr("从附近的电脑里选…")) {
					a.addOpen = true
				}
			})
		})
	})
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
