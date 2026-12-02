package uiapp

import (
	"encoding/json"
	"errors"
	"log"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
	"anyremote/internal/clientconn"
	"anyremote/internal/devicechain"
)

// MARK: - 账号
//
// The AnyRemote account (internal/accountsession, the service at defaultAccountService). Its devices are
// a signed device chain; this device keeps a copy (authStore) and hands it to its own embedded host, so
// the account's phones connect to this Mac with no pairing code, and this Mac to the account's other
// computers. The client and the embedded host load the same identity.json, so they are one device on
// the chain.
//
// The app owns the sign-in: one refresh token, rotated in one place (two holders refreshing it would
// sign the device out). It is kept in the Keychain (account_vault.go). The host gets only the chain.

// defaultAccountService is the account service the app signs in to.
const defaultAccountService = "https://account.earlyso.com"

const (
	accountRefreshAfter = 20 * time.Second // how stale the account may get while it is on screen
	accountPendingPoll  = 4 * time.Second  // while waiting to be approved
	accountChainEvery   = 5 * time.Minute  // keeping the chain fresh in the background
)

type accountState struct {
	acct      *accountsession.Session
	acctVault sessionVault

	acctUserDraft     string
	acctPassDraft     string
	acctRecoveryDraft string // join with, or reset the password with
	acctNewPassDraft  string
	acctOldPassDraft  string
	acctSignupMode    bool
	acctResetMode     bool // the signed-out form resets the password with the recovery code
	acctShowPassword  bool // the change-password form is open

	acctBusy      bool
	acctErr       string
	acctNote      string // a passing confirmation ("密码已修改")
	acctLoading   bool
	acctStatus    accountsession.Status
	acctApprovals []account.PendingApproval
	acctFetchedAt time.Time
	acctNewCode   string // a recovery code just made: shown until the person says it's written down
	acctHostErr   string // the embedded host refused the chain
}

func (a *App) accountService() string {
	if s := strings.TrimSpace(a.settings.AccountService); s != "" {
		return s
	}
	return defaultAccountService
}

func accountPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "mac"
	case "ios", "android", "windows", "linux":
		return runtime.GOOS
	}
	return runtime.GOOS
}

// setupAccount makes the sign-in and takes back the one kept from the last launch.
func (a *App) setupAccount() {
	a.acctVault = newSessionVault(a.configDir)
	a.acct = &accountsession.Session{
		Store:      a.authStore,
		DeviceName: accountDeviceName(a.authStore.Identity().DeviceName),
		Platform:   accountPlatform(),
		OnSaved: func(sv *accountsession.Saved) {
			if sv == nil {
				a.acctVault.Save("")
				return
			}
			raw, _ := json.Marshal(sv)
			a.acctVault.Save(string(raw))
		},
		OnChain: func(string, []devicechain.Record) { a.runUI(a.pushChainToHost) },
	}
	if raw := a.acctVault.Load(); raw != "" {
		var sv accountsession.Saved
		if json.Unmarshal([]byte(raw), &sv) == nil && a.acct.Restore(sv) == nil {
			a.settings.AccountUser = sv.Username
		}
	}
	go a.keepAccountFresh()
}

// keepAccountFresh re-reads the account now and then, so a device removed elsewhere stops being let in
// by this Mac's host even while the account page is closed.
func (a *App) keepAccountFresh() {
	t := time.NewTicker(accountChainEvery)
	defer t.Stop()
	a.runUI(a.refreshAccount) // at launch: picks up changes made while the app was closed
	for {
		select {
		case <-a.scanCtx.Done():
			return
		case <-t.C:
			a.runUI(a.refreshAccount)
		}
	}
}

func (a *App) signedIn() bool { return a.acct != nil && a.acct.SignedIn() }

func (a *App) accountActive() bool {
	return a.signedIn() && a.acctStatus.DeviceStatus == account.StatusActive
}

// pushChainToHost hands the chain this device holds to its embedded host (or takes it away).
func (a *App) pushChainToHost() {
	if a.localHost == nil {
		return
	}
	acct, recs := a.authStore.AccountChain()
	if acct == "" {
		a.localHost.ClearAccountChain()
		a.acctHostErr = ""
		return
	}
	if err := a.localHost.SetAccountChain(acct, recs); err != nil {
		log.Printf("account: the embedded host refused the chain: %v", err)
		a.acctHostErr = err.Error()
		return
	}
	a.acctHostErr = ""
}

// accountCall runs fn off the UI thread, then done on it with fn's error.
func (a *App) accountCall(fn func() error, done func(error)) {
	if a.acctBusy {
		return
	}
	a.acctBusy, a.acctErr, a.acctNote = true, "", ""
	go func() {
		err := fn()
		a.runUI(func() {
			a.acctBusy = false
			if err != nil {
				a.acctErr = err.Error()
			}
			if done != nil {
				done(err)
			}
		})
	}()
}

func (a *App) submitAccount(register bool) {
	user, pass := strings.TrimSpace(a.acctUserDraft), a.acctPassDraft
	if user == "" || pass == "" {
		a.acctErr = "请填写用户名和密码"
		return
	}
	svc := a.accountService()
	var st accountsession.Status
	a.accountCall(func() (err error) {
		if register {
			st, err = a.acct.Register(svc, user, pass)
		} else {
			st, err = a.acct.SignIn(svc, user, pass)
		}
		return err
	}, func(err error) {
		if err != nil {
			return
		}
		a.acctPassDraft, a.acctSignupMode = "", false
		a.settings.AccountUser = strings.ToLower(user)
		a.saveSettings()
		a.acctStatus, a.acctFetchedAt = st, time.Now()
		a.acctNewCode = st.RecoveryCode
		a.pushChainToHost()
		a.refreshAccount()
	})
}

func (a *App) submitPasswordReset() {
	user, code, pass := strings.TrimSpace(a.acctUserDraft), strings.TrimSpace(a.acctRecoveryDraft), a.acctNewPassDraft
	if user == "" || code == "" || pass == "" {
		a.acctErr = "请填写用户名、恢复码和新密码"
		return
	}
	svc := a.accountService()
	a.accountCall(func() error { return accountsession.ResetPassword(svc, user, code, pass) }, func(err error) {
		if err == nil {
			a.acctResetMode, a.acctRecoveryDraft, a.acctNewPassDraft = false, "", ""
			a.acctNote = "密码已重设，用新密码登录吧"
		}
	})
}

func (a *App) refreshAccount() {
	if !a.signedIn() || a.acctLoading {
		return
	}
	a.acctLoading = true
	if a.settings.RelayURL != "" {
		a.refreshGateway() // which of the account's computers are online through the gateway
	}
	go func() {
		st, err := a.acct.Status()
		var aps []account.PendingApproval
		if err == nil && st.DeviceStatus == account.StatusActive {
			aps, _ = a.acct.Approvals()
		}
		a.runUI(func() {
			a.acctLoading = false
			a.acctFetchedAt = time.Now()
			switch {
			case err == nil:
				if a.acctErr != "" && !a.acctBusy {
					a.acctErr = ""
				}
				a.acctStatus, a.acctApprovals = st, aps
			case !a.signedIn():
				a.acctStatus, a.acctApprovals = accountsession.Status{}, nil
				a.acctErr = "登录已失效（可能在别的设备上移除了本机），请重新登录"
			case errors.Is(err, account.ErrUnreachable):
				// Offline: the chain kept still lets the account's devices in.
			default:
				a.acctErr = err.Error()
			}
			a.pushChainToHost()
		})
	}()
}

func (a *App) signOutAccount() {
	a.acctUserDraft = a.settings.AccountUser
	a.accountCall(a.acct.SignOut, func(error) {
		a.acctStatus, a.acctApprovals, a.acctNewCode = accountsession.Status{}, nil, ""
		a.pushChainToHost()
	})
}

func (a *App) removeAccountDevice(deviceID string) {
	a.accountCall(func() error { return a.acct.RemoveDevice(deviceID) }, func(error) { a.refreshAccount() })
}

func (a *App) approveDevice(id string, ok bool) {
	a.accountCall(func() error {
		if ok {
			return a.acct.Approve(id)
		}
		return a.acct.Deny(id)
	}, func(error) { a.refreshAccount() })
}

// acctDevice is one of the account's devices, as the 电脑 list and the account page show it.
type acctDevice struct {
	DeviceID   string
	DeviceName string
	Platform   string
	LastSeen   int64
	IsSelf     bool
}

func (d acctDevice) isComputer() bool {
	switch d.Platform {
	case "ios", "android":
		return false
	case "":
		return !isPhoneName(d.DeviceName)
	}
	return true
}

// accountDevices is the account's devices this device knows of: the chain's, with the service's names.
func (a *App) accountDevices() []acctDevice {
	if !a.accountActive() {
		return nil
	}
	var out []acctDevice
	for _, d := range a.acctStatus.Devices {
		out = append(out, acctDevice{DeviceID: d.DeviceID, DeviceName: d.Name, Platform: d.Platform, LastSeen: d.LastSeen, IsSelf: d.IsSelf})
	}
	return out
}

// accountDeviceEndpoint is how to reach one of the account's computers: on the LAN or Tailscale when
// nearby, through UU, or through the Connect gateway when it is registered there. "" when it cannot be
// reached now.
func (a *App) accountDeviceEndpoint(d acctDevice) (ep, via string) {
	for _, dh := range a.discovered {
		if dh.Host.HostID == d.DeviceID {
			if dh.Source == "tailscale" {
				return dh.Endpoint, "Tailscale"
			}
			return dh.Endpoint, "局域网"
		}
	}
	if h, ok := a.uuHostFor(d.DeviceID); ok {
		return h.Endpoint, "经 UU 远程"
	}
	if a.settings.RelayURL != "" {
		for _, h := range a.gatewayHosts {
			if h.HostID == d.DeviceID && h.Online {
				return clientconn.FormatRelayEndpoint(a.settings.RelayURL, d.DeviceID), "经网关"
			}
		}
	}
	return "", ""
}

// onAccount reports whether the device with this ID is one of the account's other devices.
func (a *App) onAccount(deviceID string) bool {
	if deviceID == "" {
		return false
	}
	for _, d := range a.accountDevices() {
		if d.DeviceID == deviceID && !d.IsSelf {
			return true
		}
	}
	return false
}

// connectedTo reports whether the current connection reaches the device with this ID.
func (a *App) connectedTo(deviceID string) bool {
	return a.conn != nil && a.snapshot.Host.HostID == deviceID
}

// accountDeviceName is the name this device shows under on its account. A phone's hostname says nothing
// useful (iOS reports "localhost", and the simulator the Mac's name), so phones go by what they are.
func accountDeviceName(hostname string) string {
	switch runtime.GOOS {
	case "ios":
		return "iPhone"
	case "android":
		return "Android 手机"
	}
	return hostname
}

func isPhoneName(name string) bool {
	return strings.HasPrefix(name, "iPhone") || strings.HasPrefix(name, "iPad") || strings.HasPrefix(name, "Android")
}

func deviceIcon(d acctDevice) (string, *ui.SVG) {
	if d.isComputer() {
		return "laptopcomputer", svgLaptop
	}
	return "iphone", svgPhone
}

func (a *App) accountDeviceRow(c *ui.Context, d acctDevice, manage bool) {
	t := c.Theme()
	name := d.DeviceName
	if name == "" {
		name = d.DeviceID
	}
	sym, ic := deviceIcon(d)
	ep, via := "", ""
	if d.isComputer() && !d.IsSelf {
		ep, via = a.accountDeviceEndpoint(d)
	}
	var sub string
	switch {
	case d.IsSelf:
		sub = "本机"
	case ep != "":
		sub = "在线 · " + via
	case !d.isComputer():
		sub = "手机"
		if d.LastSeen > 0 {
			sub += " · " + formatRelativeTime(d.LastSeen) + "用过"
		}
	case d.LastSeen > 0:
		sub = "离线 · " + formatRelativeTime(d.LastSeen)
	default:
		sub = "离线"
	}
	opacity := float32(1)
	if !manage && !d.IsSelf && ep == "" {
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

// card is the page's rounded panel.
func card(c *ui.Context, fn func()) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(16).Gap(12).Radius(22).Background(t.Surface).Children(fn)
}

func (a *App) accountMessages(c *ui.Context) {
	t := c.Theme()
	if a.acctErr != "" {
		ui.Text(c, a.acctErr).FontSize(12.5).Bold().TextColor(t.Danger)
	}
	if a.acctNote != "" {
		ui.Text(c, a.acctNote).FontSize(12.5).TextColor(t.Success)
	}
}

func (a *App) accountInput(c *ui.Context, key, label string, v *string, placeholder string, password bool) ui.Element {
	t := c.Theme()
	ui.Text(c, label).FontSize(13).TextColor(t.TextMuted)
	in := ui.TextInput(c.Key(key), v).Autocorrect(false).Capitalize(ui.CapitalizeNone).
		Height(46).Radius(14).Background(t.Background).Placeholder(placeholder).Label(label)
	if password {
		in = in.Password()
	}
	return in
}

func (a *App) renderAccountPage(c *ui.Context) {
	t := c.Theme()
	_, _, bottomSafe, _ := c.SafeArea()
	if a.signedIn() && !a.acctLoading {
		stale := a.acctFetchedAt.IsZero() || time.Since(a.acctFetchedAt) > accountRefreshAfter
		waiting := a.acctStatus.DeviceStatus == account.StatusPending && time.Since(a.acctFetchedAt) > accountPendingPoll
		if stale || waiting {
			a.refreshAccount()
		}
	}

	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(560).AlignSelf(ui.Center).Padding(8, 16, a.tabBarReserve(bottomSafe), 16).Gap(24).Children(func() {
			ui.Text(c, "同一个 AnyRemote 账号里的电脑和手机互相信任，连接时不用配对码。新设备登录后，要在账号里已有的设备上批准，或者输入恢复码。").
				FontSize(14).LineHeight(1.5).TextColor(t.TextMuted).Padding(0, 4)

			switch {
			case !a.signedIn():
				if a.acctResetMode {
					a.renderPasswordResetForm(c)
				} else {
					a.renderAccountForm(c)
				}
			default:
				a.renderSignedIn(c)
			}
			a.renderUUSection(c)
		})
	})
}

func (a *App) renderSignedIn(c *ui.Context) {
	t := c.Theme()
	user := a.settings.AccountUser
	if sv := a.acct.Current(); sv != nil && sv.Username != "" {
		user = sv.Username
	}

	if a.acctNewCode != "" {
		card(c, func() {
			ui.Text(c, "请抄下恢复码").FontSize(17).Bold()
			ui.Text(c, "所有设备都丢了、或者忘了密码时，只能靠它找回账号。它只显示这一次，AnyRemote 也没有保存。").
				FontSize(13).LineHeight(1.5).TextColor(t.TextMuted)
			ui.Text(c, a.acctNewCode).Font("monospace").FontSize(20).Bold().Selectable()
			if pillButton(c.Key("acct-code-ok"), "我已抄好", true, 44).FillWidth().Clicked() {
				a.acctNewCode = ""
			}
		})
	}

	// Who is signed in
	card(c, func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			sf(c, "person.crop.circle", svgUser, 26).Color(t.Text)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, user).FontSize(16).Bold().SingleLine()
				ui.Text(c, relayDisplayHost(a.accountService())).Font("monospace").FontSize(12.5).TextColor(t.TextMuted).SingleLine().TruncateMiddle()
			})
			if pillButton(c.Key("acct-out"), "退出登录", false, 32).Clicked() {
				a.signOutAccount()
			}
		})
		a.accountMessages(c)
		if a.acctHostErr != "" && a.accountActive() {
			ui.Text(c, "本机被控还没用上账号设备列表："+a.acctHostErr).FontSize(12.5).TextColor(t.Warning)
		}
	})

	switch a.acctStatus.DeviceStatus {
	case "":
		ui.Text(c, "正在读取账号…").FontSize(13).TextColor(t.TextMuted).Padding(0, 4)
		return
	case account.StatusPending:
		a.renderPendingDevice(c)
		return
	}

	if len(a.acctApprovals) > 0 {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			sectionHeader(c, "请求加入账号的设备", "")
			groupedCard(c, func() {
				for i, ap := range a.acctApprovals {
					if i > 0 {
						ui.Divider(c).Margin(0, 0, 0, 52)
					}
					d := acctDevice{DeviceID: ap.DeviceID, DeviceName: ap.Name, Platform: ap.Platform}
					sym, ic := deviceIcon(d)
					name := ap.Name
					if name == "" {
						name = ap.DeviceID
					}
					ui.Box(c.Key("acct-ap-" + ap.ID)).FillWidth().Children(func() {
						a.deviceRowBody(c, sym, ic, name, "核对数字："+ap.Code, func() {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								if pillButton(c.Key("acct-ap-no-"+ap.ID), "拒绝", false, 32).Clicked() {
									a.approveDevice(ap.ID, false)
								}
								if pillButton(c.Key("acct-ap-ok-"+ap.ID), "允许", true, 32).Clicked() {
									a.approveDevice(ap.ID, true)
								}
							})
						})
					})
				}
			})
			ui.Text(c, "先确认那台设备上显示的两位数字和这里一样，再允许。").FontSize(12.5).TextColor(t.TextMuted).Padding(0, 4)
		})
	}

	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, "账号里的设备", "")
		groupedCard(c, func() {
			for i, d := range a.accountDevices() {
				if i > 0 {
					ui.Divider(c).Margin(0, 0, 0, 52)
				}
				a.accountDeviceRow(c, d, true)
			}
		})
		ui.Text(c, "移除后，那台设备会退出账号，本机也不再免码信任它。").FontSize(12.5).TextColor(t.TextMuted).Padding(0, 4)
	})

	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, "安全", "")
		card(c, func() {
			if a.acctShowPassword {
				a.accountInput(c, "acct-old", "原密码", &a.acctOldPassDraft, "", true)
				a.accountInput(c, "acct-new", "新密码", &a.acctNewPassDraft, "至少 8 位", true)
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					if pillButton(c.Key("acct-pw-cancel"), "取消", false, 40).Grow(1).Clicked() {
						a.acctShowPassword, a.acctOldPassDraft, a.acctNewPassDraft = false, "", ""
					}
					if pillButton(c.Key("acct-pw-save"), "保存新密码", true, 40).Grow(1).Clicked() {
						oldPw, newPw := a.acctOldPassDraft, a.acctNewPassDraft
						a.accountCall(func() error { return a.acct.ChangePassword(oldPw, newPw) }, func(err error) {
							if err == nil {
								a.acctShowPassword, a.acctOldPassDraft, a.acctNewPassDraft = false, "", ""
								a.acctNote = "密码已修改"
							}
						})
					}
				})
				return
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				if pillButton(c.Key("acct-pw"), "修改密码", false, 40).Grow(1).Clicked() {
					a.acctShowPassword = true
				}
				if pillButton(c.Key("acct-newcode"), "换新的恢复码", false, 40).Grow(1).Clicked() {
					var code string
					a.accountCall(func() (err error) { code, err = a.acct.NewRecoveryCode(); return err }, func(err error) {
						if err == nil {
							a.acctNewCode = code
						}
					})
				}
			})
			ui.Text(c, "换新的恢复码后，旧的立即作废。").FontSize(12.5).TextColor(t.TextMuted)
		})
	})
}

// renderPendingDevice is this Mac signed in but not let in yet.
func (a *App) renderPendingDevice(c *ui.Context) {
	t := c.Theme()
	card(c, func() {
		ui.Text(c, "等待批准").FontSize(17).Bold()
		ui.Text(c, "在账号里另一台已登录的设备上打开「账号」，允许这台电脑加入。核对两边显示的数字一致：").
			FontSize(13).LineHeight(1.5).TextColor(t.TextMuted)
		ui.Text(c, a.acctStatus.ApprovalCode).Font("monospace").FontSize(34).Bold().AlignSelf(ui.Center)
	})
	card(c, func() {
		ui.Text(c, "手边没有其他设备？").FontSize(15).Bold()
		in := a.accountInput(c, "acct-rc", "恢复码", &a.acctRecoveryDraft, "XXXX-XXXX-XXXX-XXXX-XXXX-XXXX", false)
		label := "用恢复码加入"
		if a.acctBusy {
			label = "请稍候…"
		}
		if pillButton(c.Key("acct-rc-join"), label, true, 44).FillWidth().Clicked() || in.Submitted() {
			code := a.acctRecoveryDraft
			a.accountCall(func() error { return a.acct.JoinWithRecoveryCode(code) }, func(err error) {
				if err == nil {
					a.acctRecoveryDraft = ""
					a.refreshAccount()
				}
			})
		}
	})
}

func (a *App) renderAccountForm(c *ui.Context) {
	if a.acctUserDraft == "" {
		a.acctUserDraft = a.settings.AccountUser
	}
	title, action, switchLabel := "登录账号", "登录", "没有账号？注册一个"
	if a.acctSignupMode {
		title, action, switchLabel = "注册账号", "注册并登录", "已有账号？去登录"
	}
	card(c, func() {
		ui.Text(c, title).FontSize(17).Bold()
		a.accountInput(c, "acct-user", "用户名", &a.acctUserDraft, "3–32 位小写字母、数字或 . _ -", false)
		pass := a.accountInput(c, "acct-pass", "密码", &a.acctPassDraft, "至少 8 位", true)
		a.accountMessages(c)
		label := action
		if a.acctBusy {
			label = "请稍候…"
		}
		if pillButton(c.Key("acct-submit"), label, true, 48).FillWidth().Clicked() || pass.Submitted() {
			a.submitAccount(a.acctSignupMode)
		}
		if pillButton(c.Key("acct-switch"), switchLabel, false, 36).FillWidth().Clicked() {
			a.acctSignupMode, a.acctErr, a.acctNote = !a.acctSignupMode, "", ""
		}
		if !a.acctSignupMode && pillButton(c.Key("acct-forgot"), "忘记密码？用恢复码重设", false, 36).FillWidth().Clicked() {
			a.acctResetMode, a.acctErr, a.acctNote = true, "", ""
		}
	})
}

func (a *App) renderPasswordResetForm(c *ui.Context) {
	t := c.Theme()
	card(c, func() {
		ui.Text(c, "重设密码").FontSize(17).Bold()
		ui.Text(c, "AnyRemote 账号没有邮箱，忘记密码要用注册时抄下的恢复码。").FontSize(13).TextColor(t.TextMuted)
		a.accountInput(c, "acct-rs-user", "用户名", &a.acctUserDraft, "", false)
		a.accountInput(c, "acct-rs-code", "恢复码", &a.acctRecoveryDraft, "XXXX-XXXX-XXXX-XXXX-XXXX-XXXX", false)
		pass := a.accountInput(c, "acct-rs-pass", "新密码", &a.acctNewPassDraft, "至少 8 位", true)
		a.accountMessages(c)
		label := "重设密码"
		if a.acctBusy {
			label = "请稍候…"
		}
		if pillButton(c.Key("acct-rs-submit"), label, true, 48).FillWidth().Clicked() || pass.Submitted() {
			a.submitPasswordReset()
		}
		if pillButton(c.Key("acct-rs-back"), "返回登录", false, 36).FillWidth().Clicked() {
			a.acctResetMode, a.acctErr = false, ""
		}
	})
}
