package uiapp

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/clientconn"
	"anyremote/internal/relay"
)

// MARK: - 账号
//
// An account lives on a Connect gateway. Signing in binds this device's key to the account; the account's
// devices then see each other here and connect without pairing codes (the embedded host trusts them, see
// host.SetAccount). This device itself is listed as 本机 and never offered as something to connect to.

// accountRefreshAfter is how stale the device list may get while the account is on screen.
const accountRefreshAfter = 20 * time.Second

type accountState struct {
	acctGatewayDraft string
	acctUserDraft    string
	acctPassDraft    string
	acctSignupMode   bool
	acctBusy         bool
	acctErr          string
	acctLoading      bool
	acctInfo         relay.AccountInfo
	acctFetchedAt    time.Time
}

func (a *App) signedIn() bool {
	return a.settings.AccountToken != "" && a.settings.AccountGateway != ""
}

// applyAccountToHost tells the embedded host which account to trust devices from.
func (a *App) applyAccountToHost() {
	if a.localHost == nil {
		return
	}
	if a.signedIn() {
		a.localHost.SetAccount(a.settings.AccountGateway, a.settings.AccountToken)
	} else {
		a.localHost.SetAccount("", "")
	}
}

func (a *App) submitAccount(register bool) {
	if a.acctBusy {
		return
	}
	gw := strings.TrimSpace(a.acctGatewayDraft)
	user := strings.TrimSpace(a.acctUserDraft)
	pass := a.acctPassDraft
	switch {
	case gw == "":
		a.acctErr = "请填写网关地址"
		return
	case user == "" || pass == "":
		a.acctErr = "请填写用户名和密码"
		return
	}
	id := a.authStore.Identity()
	proof := relay.SignDeviceProof(id.DeviceID, id.DeviceName, id.PrivateKey, time.Now())
	a.acctBusy, a.acctErr = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var (
			resp relay.SignInResponse
			err  error
		)
		if register {
			resp, err = relay.SignUp(ctx, gw, user, pass, proof)
		} else {
			resp, err = relay.SignIn(ctx, gw, user, pass, proof)
		}
		a.runUI(func() {
			a.acctBusy = false
			if err != nil {
				a.acctErr = err.Error()
				return
			}
			a.acctPassDraft = ""
			a.acctSignupMode = false
			a.settings.AccountGateway = gw
			a.settings.AccountUser = resp.Username
			a.settings.AccountToken = resp.Token
			// The account's gateway is also where this computer registers, so the account's other devices
			// can reach it from any network; its key is bound now, so the gateway lets it in at once.
			if !sameGateway(a.settings.RelayURL, gw) {
				a.settings.RelayURL = gw
				a.settings.RelayToken = ""
				a.gatewayHosts = nil
			}
			a.applyHostRelay() // saves the settings
			a.applyAccountToHost()
			a.acctInfo = relay.AccountInfo{}
			a.refreshAccount()
		})
	}()
}

func sameGateway(x, y string) bool {
	return relay.HTTPBase(x) == relay.HTTPBase(y)
}

func (a *App) refreshAccount() {
	if !a.signedIn() || a.acctLoading {
		return
	}
	gw, tok := a.settings.AccountGateway, a.settings.AccountToken
	a.acctLoading = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		info, err := relay.FetchAccount(ctx, gw, tok)
		a.runUI(func() {
			a.acctLoading = false
			a.acctFetchedAt = time.Now()
			if a.settings.AccountToken != tok {
				return
			}
			switch {
			case err == nil:
				a.acctErr = ""
				a.acctInfo = info
				if info.Username != "" && info.Username != a.settings.AccountUser {
					a.settings.AccountUser = info.Username
					a.saveSettings()
				}
			case errors.Is(err, relay.ErrNotSignedIn):
				a.clearAccount()
				a.acctErr = "登录已失效（可能在别的设备上移除了本机），请重新登录"
			default:
				a.acctErr = err.Error()
			}
			if a.localHost != nil {
				a.localHost.RefreshAccount()
			}
		})
	}()
}

func (a *App) clearAccount() {
	a.settings.AccountToken = ""
	a.acctInfo = relay.AccountInfo{}
	a.saveSettings()
	a.applyAccountToHost()
}

func (a *App) signOutAccount() {
	gw, tok := a.settings.AccountGateway, a.settings.AccountToken
	a.acctUserDraft = a.settings.AccountUser
	a.clearAccount()
	a.acctErr = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = relay.SignOut(ctx, gw, tok) // best effort: the token is gone here either way
	}()
}

func (a *App) removeAccountDevice(deviceID string) {
	gw, tok := a.settings.AccountGateway, a.settings.AccountToken
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		err := relay.RemoveAccountDevice(ctx, gw, tok, deviceID)
		a.runUI(func() {
			if err != nil {
				a.acctErr = err.Error()
				return
			}
			a.refreshAccount()
		})
	}()
}

// accountDeviceEndpoint is how to reach one of the account's devices: on the LAN when it is nearby,
// otherwise through the account's gateway. "" when it cannot be reached.
func (a *App) accountDeviceEndpoint(d relay.AccountDeviceStatus) (ep, via string) {
	for _, dh := range a.discovered {
		if dh.Host.HostID == d.DeviceID {
			if dh.Source == "tailscale" {
				return dh.Endpoint, "Tailscale"
			}
			return dh.Endpoint, "局域网"
		}
	}
	if d.Online {
		return clientconn.FormatRelayEndpoint(a.settings.AccountGateway, d.DeviceID), "经网关"
	}
	return "", ""
}

// connectedTo reports whether the current connection reaches the device with this ID.
func (a *App) connectedTo(deviceID string) bool {
	return a.conn != nil && a.snapshot.Host.HostID == deviceID
}

// renderAccountDevicesSection is the account's block on the 电脑 page: a sign-in row, or the account's
// other devices with a connect button each.
func (a *App) renderAccountDevicesSection(c *ui.Context) {
	t := c.Theme()
	if a.signedIn() && (a.acctFetchedAt.IsZero() || time.Since(a.acctFetchedAt) > accountRefreshAfter) {
		a.refreshAccount()
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		note := ""
		if a.signedIn() {
			note = a.settings.AccountUser
		}
		sectionHeader(c, "我的设备 · 账号", note)
		groupedCard(c, func() {
			if !a.signedIn() {
				row := ui.ButtonBase(c.Key("dev-account")).FillWidth().Label("登录账号")
				row.Children(func() {
					a.deviceRowBody(c, "person.crop.circle", svgUser, "登录账号", "同一账号下的设备互相信任，连接不用配对码", func() {
						sf(c, "chevron.right", svgChevronRight, 13).Color(t.TextMuted)
					})
				})
				if row.Clicked() {
					a.openAccountPage()
				}
				return
			}
			count := 0
			for _, d := range a.acctInfo.Devices {
				if d.IsSelf {
					continue
				}
				if count > 0 {
					ui.Divider(c).Margin(0, 0, 0, 52)
				}
				count++
				a.accountDeviceRow(c, d, false)
			}
			if count == 0 {
				msg := "账号下还没有别的设备。在另一台电脑或手机上登录同一账号即可。"
				if a.acctLoading && a.acctFetchedAt.IsZero() {
					msg = "正在读取…"
				}
				ui.Row(c).FillWidth().Padding(18, 16).Children(func() {
					ui.Text(c, msg).FontSize(13).TextColor(t.TextMuted)
				})
			}
			ui.Divider(c).Margin(0, 0, 0, 52)
			row := ui.ButtonBase(c.Key("dev-account-manage")).FillWidth().Label("管理账号")
			row.Children(func() {
				a.deviceRowBody(c, "person.crop.circle", svgUser, "管理账号", a.settings.AccountUser+" · "+relayDisplayHost(a.settings.AccountGateway), func() {
					sf(c, "chevron.right", svgChevronRight, 13).Color(t.TextMuted)
				})
			})
			if row.Clicked() {
				a.openAccountPage()
			}
		})
	})
}

func (a *App) accountDeviceRow(c *ui.Context, d relay.AccountDeviceStatus, manage bool) {
	t := c.Theme()
	name := d.DeviceName
	if name == "" {
		name = d.DeviceID
	}
	sym, ic := "laptopcomputer", svgLaptop
	ep, via := a.accountDeviceEndpoint(d)
	var sub string
	switch {
	case d.IsSelf:
		sub = "本机"
	case ep != "":
		sub = "在线 · " + via
	case d.LastSeen > 0:
		sub = "离线 · " + formatRelativeTime(d.LastSeen)
	default:
		sub = "离线"
	}
	if !d.IsSelf && !d.HasGUI && d.Online {
		sym, ic = "server.rack", svgServer
		sub += " · 仅终端"
	}
	opacity := float32(1)
	if !d.IsSelf && ep == "" {
		opacity = 0.5
	}
	ui.Box(c.Key("acct-dev-" + d.DeviceID)).FillWidth().Opacity(opacity).Children(func() {
		a.deviceRowBody(c, sym, ic, name, sub, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				switch {
				case d.IsSelf:
					// A device does not control itself: no connect button for 本机.
				case a.connectedTo(d.DeviceID):
					ui.Text(c, "已连接").FontSize(13).Bold().TextColor(t.Success)
				case ep != "":
					if pillButton(c.Key("acct-conn-"+d.DeviceID), "连接", false, 32).Clicked() {
						a.selectedHostID = ep
						a.endpointInput = ep
						a.connectToEndpoint(ep, "")
					}
				}
				if manage && !d.IsSelf {
					if pillButton(c.Key("acct-rm-"+d.DeviceID), "移除", false, 32).Clicked() {
						a.removeAccountDevice(d.DeviceID)
					}
				}
			})
		})
	})
}

func (a *App) openAccountPage() {
	if a.mode == modeWindowStream {
		a.leaveStreamToBrowser()
	}
	a.page = navAccount
	if a.signedIn() {
		a.refreshAccount()
	}
}

func (a *App) renderAccountPage(c *ui.Context) {
	t := c.Theme()
	_, _, bottomSafe, _ := c.SafeArea()
	if a.signedIn() && (a.acctFetchedAt.IsZero() || time.Since(a.acctFetchedAt) > accountRefreshAfter) {
		a.refreshAccount()
	}

	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(560).AlignSelf(ui.Center).Padding(8, 16, a.tabBarReserve(bottomSafe), 16).Gap(24).Children(func() {
			ui.Text(c, "账号保存在你的 Connect 网关上。同一账号下的电脑和手机互相信任，连接时不用配对码；本机不会出现在可连接的列表里。").
				FontSize(14).LineHeight(1.5).TextColor(t.TextMuted).Padding(0, 4)

			if !a.signedIn() {
				a.renderAccountForm(c)
				return
			}

			// Who is signed in
			ui.Column(c).FillWidth().Padding(16).Gap(12).Radius(22).Background(t.Surface).Children(func() {
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					sf(c, "person.crop.circle", svgUser, 26).Color(t.Text)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, a.settings.AccountUser).FontSize(16).Bold().SingleLine()
						ui.Text(c, relayDisplayHost(a.settings.AccountGateway)).Font("monospace").FontSize(12.5).TextColor(t.TextMuted).SingleLine().TruncateMiddle()
					})
					if pillButton(c.Key("acct-out"), "退出登录", false, 32).Clicked() {
						a.signOutAccount()
					}
				})
				if a.acctErr != "" {
					ui.Text(c, a.acctErr).FontSize(12.5).Bold().TextColor(t.Danger)
				}
				if a.localHost != nil {
					if _, hostErr := a.localHost.AccountStatus(); hostErr != "" && a.acctErr == "" {
						ui.Text(c, "本机被控暂时读不到账号设备："+hostErr).FontSize(12.5).TextColor(t.Warning)
					}
				}
			})

			ui.Column(c).FillWidth().Gap(8).Children(func() {
				sectionHeader(c, "账号下的设备", "")
				groupedCard(c, func() {
					if len(a.acctInfo.Devices) == 0 {
						ui.Row(c).FillWidth().Padding(18, 16).Children(func() {
							ui.Text(c, "正在读取…").FontSize(13).TextColor(t.TextMuted)
						})
						return
					}
					for i, d := range a.acctInfo.Devices {
						if i > 0 {
							ui.Divider(c).Margin(0, 0, 0, 52)
						}
						a.accountDeviceRow(c, d, true)
					}
				})
				ui.Text(c, "移除后，那台设备会被退出登录，本机也不再免码信任它。").FontSize(12.5).TextColor(t.TextMuted).Padding(0, 4)
			})
		})
	})
}

func (a *App) renderAccountForm(c *ui.Context) {
	t := c.Theme()
	if a.acctGatewayDraft == "" {
		a.acctGatewayDraft = a.settings.AccountGateway
		if a.acctGatewayDraft == "" {
			a.acctGatewayDraft = a.settings.RelayURL
		}
	}
	if a.acctUserDraft == "" {
		a.acctUserDraft = a.settings.AccountUser
	}
	title, action, switchLabel := "登录账号", "登录", "没有账号？注册一个"
	if a.acctSignupMode {
		title, action, switchLabel = "注册账号", "注册并登录", "已有账号？去登录"
	}
	ui.Column(c).FillWidth().Padding(16).Gap(12).Radius(22).Background(t.Surface).Children(func() {
		ui.Text(c, title).FontSize(17).Bold()
		ui.Text(c, "网关地址").FontSize(13).TextColor(t.TextMuted)
		ui.TextInput(c.Key("acct-gw"), &a.acctGatewayDraft).
			Keyboard(ui.KeyboardURL).Autocorrect(false).Capitalize(ui.CapitalizeNone).ReturnKey(ui.ReturnNext).
			Font("monospace").Height(46).Radius(14).Background(t.Background).
			Placeholder("wss://relay.example.dev").Label("网关地址")
		ui.Text(c, "用户名").FontSize(13).TextColor(t.TextMuted)
		ui.TextInput(c.Key("acct-user"), &a.acctUserDraft).
			Autocorrect(false).Capitalize(ui.CapitalizeNone).ReturnKey(ui.ReturnNext).
			Height(46).Radius(14).Background(t.Background).
			Placeholder("3–32 位字母、数字或 _ . - @").Label("用户名")
		ui.Text(c, "密码").FontSize(13).TextColor(t.TextMuted)
		pass := ui.TextInput(c.Key("acct-pass"), &a.acctPassDraft).Password().
			Autocorrect(false).Capitalize(ui.CapitalizeNone).ReturnKey(ui.ReturnDone).
			Height(46).Radius(14).Background(t.Background).
			Placeholder("至少 8 位").Label("密码")
		if a.acctErr != "" {
			ui.Text(c, a.acctErr).FontSize(12.5).Bold().TextColor(t.Danger)
		}
		label := action
		if a.acctBusy {
			label = "请稍候…"
		}
		if pillButton(c.Key("acct-submit"), label, true, 48).FillWidth().Clicked() || pass.Submitted() {
			a.submitAccount(a.acctSignupMode)
		}
		if pillButton(c.Key("acct-switch"), switchLabel, false, 36).FillWidth().Clicked() {
			a.acctSignupMode = !a.acctSignupMode
			a.acctErr = ""
		}
	})
}
