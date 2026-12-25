package uiapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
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
const defaultAccountService = "https://anyremote.0oq.net"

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
	acctResetMode     bool   // the signed-out form resets the password with the recovery code
	acctShowPassword  bool   // the change-password form is open
	acctLinkPassword  bool   // the set-a-password form (for an account made with GitHub/Google) is open
	acctConfirmUnlink string // the sign-in whose 解绑 was clicked once: the next click removes it

	acctNewWay      *accountsession.NewWay // the way just signed in with has no account yet (newway_ui.go)
	acctUseExisting bool                   // … and the person has one: they sign in to it the old way
	acctMerge       *account.MergeOffer    // the way just bound is another account's (merge_ui.go)
	acctDoneText    string                 // what the sign-in sheet says as it closes

	acctBusy       bool
	acctErr        string
	acctNote       string // a passing confirmation ("密码已修改")
	acctLoading    bool
	acctStatus     accountsession.Status
	acctSignIns    []account.SignIn // the account's latest sign-ins, newest first
	acctSignInsAll bool             // 登录记录 shows them all, not the first few
	acctFetchedAt  time.Time
	acctNewCode    string // a recovery code just made: shown until the person says it's written down
	acctHostErr    string // the embedded host refused the chain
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
		OnLeft: func() {
			a.runUI(func() {
				if a.localHost != nil {
					a.localHost.ClearAccountChain()
				}
			})
		},
	}
	if raw := a.acctVault.Load(); raw != "" {
		var sv accountsession.Saved
		if json.Unmarshal([]byte(raw), &sv) == nil && a.acct.Restore(sv) == nil {
			a.settings.AccountUser = sv.Username
		}
	}
	if !a.signedIn() && tailnetAutoStart && a.settings.SignInProviders == nil {
		a.loadProviders() // warm sign-in ways in the background so opening 登录 shows buttons at once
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

// relayAccessToken is an access token for a gateway that takes account sign-ins, while this device is
// signed in and approved on its account. Safe off the UI thread.
func (a *App) relayAccessToken(ctx context.Context) (string, error) {
	if a.acct == nil || !a.acct.SignedIn() {
		return "", accountsession.ErrNotSignedIn
	}
	return a.acct.AccessToken(ctx)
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
		a.localHost.LoseAccountChain() // leaving the account here is OnLeft's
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
		a.acctErr = tr("请填写用户名和密码")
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
		a.settings.AccountUser = strings.ToLower(user)
		a.afterSignIn(st)
	})
}

// afterSignIn takes a sign-in that went through, however it was made.
func (a *App) afterSignIn(st accountsession.Status) {
	if a.newWayAsked(st) {
		return
	}
	a.cancelOAuth()
	a.acctDoneText = signInDoneText(st, a.acctNewWay)
	if st.Linked != "" || st.LinkError != "" {
		a.acctNote = a.acctDoneText
	}
	a.acctNewWay, a.acctUseExisting = nil, false
	if st.Provider != "" {
		a.settings.LastSignInWay = st.Provider
	}
	a.acctPassDraft, a.acctSignupMode = "", false
	a.emailSent, a.emailUnverified = "", false
	if sv := a.acct.Current(); sv != nil && sv.Username != "" {
		a.settings.AccountUser = sv.Username
	}
	a.saveSettings()
	a.acctStatus, a.acctFetchedAt = st, time.Now()
	a.acctNewCode = st.RecoveryCode
	a.pushChainToHost()
	a.refreshAccount()
}

func (a *App) submitPasswordReset() {
	user, code, pass := strings.TrimSpace(a.acctUserDraft), strings.TrimSpace(a.acctRecoveryDraft), a.acctNewPassDraft
	if user == "" || code == "" || pass == "" {
		a.acctErr = tr("请填写用户名、恢复码和新密码")
		return
	}
	svc := a.accountService()
	a.accountCall(func() error { return accountsession.ResetPassword(svc, user, code, pass) }, func(err error) {
		if err == nil {
			a.acctResetMode, a.acctRecoveryDraft, a.acctNewPassDraft = false, "", ""
			a.acctNote = tr("密码已重设，用新密码登录吧")
		}
	})
}

func (a *App) refreshAccount() {
	if !a.signedIn() || a.acctLoading {
		return
	}
	a.acctLoading = true
	go func() {
		st, err := a.acct.Status()
		var ins []account.SignIn
		if err == nil && st.DeviceStatus == account.StatusActive {
			ins, _ = a.acct.SignIns() // an older service has no history: none shows
		}
		a.runUI(func() {
			a.acctLoading = false
			a.acctFetchedAt = time.Now()
			switch {
			case err == nil:
				if a.acctErr != "" && !a.acctBusy {
					a.acctErr = ""
				}
				a.acctStatus, a.acctSignIns = st, ins
				if st.Provider != "" && a.settings.LastSignInWay != st.Provider {
					a.settings.LastSignInWay = st.Provider
					a.saveSettings()
				}
			case !a.signedIn():
				a.acctStatus, a.acctSignIns = accountsession.Status{}, nil
				a.acctErr = tr("登录已失效（可能在别的设备上移除了本机），请重新登录。以前允许过的设备仍能连接这台电脑")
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
		a.acctStatus, a.acctSignIns, a.acctNewCode = accountsession.Status{}, nil, ""
		a.pushChainToHost()
	})
}

func (a *App) removeAccountDevice(deviceID string) {
	a.accountCall(func() error { return a.acct.RemoveDevice(deviceID) }, func(error) { a.refreshAccount() })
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

// accountDevices is the account's devices this device knows of: the chain's. A computer goes by the name
// it gave itself when it was last seen here; the service only has the one it signed in with.
func (a *App) accountDevices() []acctDevice {
	for _, dh := range a.discovered {
		if n := strings.TrimSuffix(dh.Host.Hostname, ".local"); n != "" && dh.Host.HostID != "" {
			if a.heardNames == nil {
				a.heardNames = map[string]string{}
			}
			a.heardNames[dh.Host.HostID] = n
		}
	}
	out := a.registeredDevices()
	for i, d := range out {
		if n := a.heardNames[d.DeviceID]; n != "" && d.isComputer() {
			out[i].DeviceName = n
		}
	}
	return out
}

// registeredDevices is the account's devices with the names they signed in with.
func (a *App) registeredDevices() []acctDevice {
	if a.accountActive() {
		var out []acctDevice
		for _, d := range a.acctStatus.Devices {
			out = append(out, acctDevice{DeviceID: d.DeviceID, DeviceName: d.Name, Platform: d.Platform, LastSeen: d.LastSeen, IsSelf: d.IsSelf})
		}
		return out
	}
	if !a.signedIn() || a.acctStatus.DeviceStatus != "" || a.authStore == nil {
		return nil
	}
	_, recs := a.authStore.AccountChain()
	if len(recs) == 0 {
		return nil
	}
	selfID := a.authStore.Identity().DeviceID
	active := map[string]acctDevice{}
	var order []string
	for _, r := range recs {
		switch r.Op {
		case devicechain.OpGenesis, devicechain.OpAdd:
			if r.DeviceID == "" {
				continue
			}
			if _, ok := active[r.DeviceID]; !ok {
				order = append(order, r.DeviceID)
			}
			active[r.DeviceID] = acctDevice{
				DeviceID:   r.DeviceID,
				DeviceName: r.DeviceName,
				Platform:   r.Platform,
				LastSeen:   r.TS,
				IsSelf:     r.DeviceID == selfID,
			}
		case devicechain.OpRemove:
			delete(active, r.DeviceID)
		}
	}
	var out []acctDevice
	for _, id := range order {
		if d, ok := active[id]; ok {
			out = append(out, d)
		}
	}
	return out
}

// accountDeviceEndpoint is how to reach one of the account's computers: on the LAN, else on
// Tailscale. "" when it cannot be reached now.
func (a *App) accountDeviceEndpoint(d acctDevice) (ep, via string) {
	for _, dh := range a.discovered {
		if dh.Host.HostID == d.DeviceID {
			if dh.Source == "tailscale" {
				return dh.Endpoint, "Tailscale"
			}
			return dh.Endpoint, tr("局域网")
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
		return tr("Android 手机")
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
		sub = tr("本机")
	case ep != "":
		sub = tr("在线 · ") + via
	case !d.isComputer():
		sub = tr("手机")
		if d.LastSeen > 0 {
			sub += " · " + formatRelativeTime(d.LastSeen) + tr("用过")
		}
	case d.LastSeen > 0:
		sub = tr("离线 · ") + formatRelativeTime(d.LastSeen)
	default:
		sub = tr("离线")
	}
	failed := false
	if !d.IsSelf {
		if msg := a.failureAt(ep); ep != "" && msg != "" {
			sub, failed = msg, true
		}
	}
	opacity := float32(1)
	if !manage && !d.IsSelf && ep == "" {
		opacity = 0.5
	}
	ui.Box(c.Key("acct-dev-" + d.DeviceID)).FillWidth().Opacity(opacity).Children(func() {
		a.deviceRowContent(c, sym, ic, name, sub, failed, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				switch {
				case d.IsSelf:
					// A device does not control itself: no connect button for 本机.
				case a.connectedTo(d.DeviceID):
					ui.Text(c, tr("已连接")).FontSize(13).Bold().TextColor(t.Success)
				case ep != "":
					if pillButton(c.Key("acct-conn-"+d.DeviceID), tr("连接"), false, 32).Clicked() {
						a.selectedHostID = ep
						a.endpointInput = ep
						a.connectToEndpoint(ep)
					}
				}
				if manage && !d.IsSelf {
					if pillButton(c.Key("acct-rm-"+d.DeviceID), tr("移除"), false, 32).Clicked() {
						a.removeAccountDevice(d.DeviceID)
					}
				}
			})
		})
	})
}

// openSignIn asks to sign in: a Mac shows the form as a sheet over the page it is on, a phone goes
// to 账号.
func (a *App) openSignIn() {
	if a.signedIn() {
		a.openAccountPage()
		return
	}
	a.addOpen = false
	a.oauth.providersFailed = false // opening it again asks the service again
	a.acctErr, a.acctNote = "", ""
	a.forgetNewWay()
	a.signInOpen, a.signInMore = true, false
}

// renderMacSignInDialog is the sign-in sheet; it closes once signed in.
func (a *App) renderMacSignInDialog(c *ui.Context) {
	if a.signedIn() && !a.acctBusy { // after the call is done, when a new account has its recovery code
		a.signInOpen = false
		a.acctPassDraft = ""
		if a.acctNewCode != "" {
			// Just registered: the recovery code is shown once, on 账号.
			a.openAccountPage()
		} else {
			c.Toast(firstNonEmpty(a.acctDoneText, tr("已登录")))
		}
		return
	}
	macSheet(c, &a.signInOpen, 340, func() {
		ui.Column(c).FillWidth().Gap(10).Padding(2, 4, 0, 4).Children(func() {
			a.renderMacSignIn(c, func() {
				a.cancelOAuth()
				a.forgetNewWay()
				a.signInOpen, a.acctPassDraft, a.acctErr = false, "", ""
			})
		})
	})
}

// openAccountPage shows the AnyRemote account: beside the sidebar on its page of 设置.
func (a *App) openAccountPage() {
	if a.mode == modeWindowStream {
		a.leaveStreamToBrowser()
	}
	if a.desktop && a.signedIn() {
		a.OpenPreferences()
		a.prefsSub = "anyremote"
	} else {
		a.page = navAccount
	}
	if a.signedIn() {
		a.refreshAccount()
	}
}

// card is the page's rounded panel: a System Settings group on a Mac, a large rounded panel on a phone.
func card(c *ui.Context, fn func()) {
	t := c.Theme()
	if macStyle {
		ui.Column(c).FillWidth().Padding(14).Gap(10).Radius(12).Background(macGroupFill(t)).Children(fn)
		return
	}
	ui.Column(c).FillWidth().Padding(16).Gap(12).Radius(22).Background(t.Surface).Children(fn)
}

// styledField sizes a text input for where it shows: a macOS text field, or a phone's tall one.
func styledField(c *ui.Context, in ui.Element) ui.Element {
	if macStyle {
		return macField(c, in).Height(28)
	}
	return in.Height(46).Radius(14).Background(c.Theme().Background)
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
	if label != "" {
		ui.Text(c, label).FontSize(macOr(12, 13)).TextColor(t.TextMuted)
	}
	in := styledField(c, ui.TextInput(c.Key(key), v).Autocorrect(false).Capitalize(ui.CapitalizeNone).
		Placeholder(placeholder).Label(label))
	if password {
		in = in.Password()
	}
	return in
}

// freshenAccount reads the account again when what its page shows is old.
func (a *App) freshenAccount() {
	if !a.signedIn() || a.acctLoading {
		return
	}
	stale := a.acctFetchedAt.IsZero() || time.Since(a.acctFetchedAt) > accountRefreshAfter
	waiting := a.acctStatus.DeviceStatus == account.StatusPending && time.Since(a.acctFetchedAt) > accountPendingPoll
	if stale || waiting {
		a.refreshAccount()
	}
}

func (a *App) renderAccountPage(c *ui.Context) {
	t := c.Theme()
	_, _, bottomSafe, _ := c.SafeArea()
	if a.desktop && a.signedIn() { // signed in on this page: the account is one of 设置's
		a.openAccountPage()
		a.renderPreferencesPage(c)
		return
	}
	a.freshenAccount()

	if macStyle && !a.signedIn() {
		// A Mac's sign-in, as macOS shows one: a narrow form in the middle, links under the button.
		ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).Width(320).AlignSelf(ui.Center).Padding(72, 0, 32, 0).Gap(10).Children(func() {
				a.renderMacSignIn(c, nil)
			})
		})
		return
	}
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(560).AlignSelf(ui.Center).Padding(8, 16, a.tabBarReserve(bottomSafe), 16).Gap(24).Children(func() {
			ui.Text(c, tr("登录同一个 AnyRemote 账号的电脑和手机会自动加入，不用配对码。新设备第一次连接要在电脑上点允许，以后直接连。")).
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
		})
	})
}

// renderNewRecoveryCode is the recovery code, once, right after it was made.
func (a *App) renderNewRecoveryCode(c *ui.Context) {
	t := c.Theme()
	if a.acctNewCode != "" {
		card(c, func() {
			ui.Text(c, tr("请抄下恢复码")).FontSize(17).Bold()
			ui.Text(c, tr("所有设备都丢了、或者忘了密码时，只能靠它找回账号。它只显示这一次，AnyRemote 也没有保存。")).
				FontSize(13).LineHeight(1.5).TextColor(t.TextMuted)
			ui.Text(c, a.acctNewCode).Font("monospace").FontSize(20).Bold().Selectable()
			if pillButton(c.Key("acct-code-ok"), tr("我已抄好"), true, 44).FillWidth().Clicked() {
				a.acctNewCode = ""
			}
		})
	}

}

func (a *App) renderSignedIn(c *ui.Context) {
	t := c.Theme()
	a.renderNewRecoveryCode(c)
	// Who is signed in
	card(c, func() {
		a.renderProfileCard(c)
		a.accountMessages(c)
		if a.acctHostErr != "" && a.accountActive() {
			ui.Text(c, tr("本机被控还没用上账号设备列表：")+a.acctHostErr).FontSize(12.5).TextColor(t.Warning)
		}
	})

	switch a.acctStatus.DeviceStatus {
	case "":
		ui.Text(c, tr("正在读取账号…")).FontSize(13).TextColor(t.TextMuted).Padding(0, 4)
		return
	case account.StatusPending:
		a.renderPendingDevice(c)
		return
	}

	a.renderAccountDevices(c)
	a.renderSignInMethods(c, waysAll)
	a.renderSignInHistory(c)
	a.renderAccountSecurity(c)
}

// renderAccountSecurity is the password, the recovery code and deleting the account.
func (a *App) renderAccountSecurity(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("安全"), "")
		card(c, func() {
			if a.acctShowPassword {
				a.accountInput(c, "acct-old", tr("原密码"), &a.acctOldPassDraft, "", true)
				a.accountInput(c, "acct-new", tr("新密码"), &a.acctNewPassDraft, tr("至少 8 位"), true)
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					if pillButton(c.Key("acct-pw-cancel"), tr("取消"), false, 40).Grow(1).Clicked() {
						a.acctShowPassword, a.acctOldPassDraft, a.acctNewPassDraft = false, "", ""
					}
					if pillButton(c.Key("acct-pw-save"), tr("保存新密码"), true, 40).Grow(1).Clicked() {
						oldPw, newPw := a.acctOldPassDraft, a.acctNewPassDraft
						a.accountCall(func() error { return a.acct.ChangePassword(oldPw, newPw) }, func(err error) {
							if err == nil {
								a.acctShowPassword, a.acctOldPassDraft, a.acctNewPassDraft = false, "", ""
								a.acctNote = tr("密码已修改")
							}
						})
					}
				})
				return
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				if _, ok := a.identityFor(account.ProviderPassword); ok && pillButton(c.Key("acct-pw"), tr("修改密码"), false, 40).Grow(1).Clicked() {
					a.acctShowPassword = true
				}
				if pillButton(c.Key("acct-newcode"), tr("换新的恢复码"), false, 40).Grow(1).Clicked() {
					var code string
					a.accountCall(func() (err error) { code, err = a.acct.NewRecoveryCode(); return err }, func(err error) {
						if err == nil {
							a.acctNewCode = code
						}
					})
				}
			})
			ui.Text(c, tr("换新的恢复码后，旧的立即作废。")).FontSize(12.5).TextColor(t.TextMuted)
			ui.Divider(c)
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("删除账号和里面的所有内容，不能恢复。")).FontSize(12.5).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				if pillButton(c.Key("acct-delete"), tr("注销账号…"), false, 32).Clicked() && !a.acctBusy {
					a.deleteAsk = true
				}
			})
		})
	})
}

// renderPendingDevice is this Mac signed in but not on the account's chain yet. It joins on its own as
// the account is read (accountsession.Session.Status), so this shows only for a moment, or while the
// service can't be reached.
func (a *App) renderPendingDevice(c *ui.Context) {
	t := c.Theme()
	card(c, func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).Size(18, 18)
			ui.Text(c, tr("正在加入账号…")).FontSize(15).Bold()
		})
		ui.Text(c, tr("这台电脑会自动加入账号，不用在别的设备上批准。")).
			FontSize(13).LineHeight(1.5).TextColor(t.TextMuted)
		if a.acctErr != "" && !a.acctBusy {
			if pillButton(c.Key("acct-join-retry"), tr("重试"), false, 36).Clicked() {
				a.acctErr = ""
				a.refreshAccount()
			}
		}
	})
}

func (a *App) renderAccountForm(c *ui.Context) {
	if a.acctUserDraft == "" {
		a.acctUserDraft = a.settings.AccountUser
	}
	title, action, switchLabel := tr("登录账号"), tr("登录"), tr("没有账号？注册一个")
	if a.acctSignupMode {
		title, action, switchLabel = tr("注册账号"), tr("注册并登录"), tr("已有账号？去登录")
	}
	a.loadProviders()
	if a.emailForm() {
		title, note := a.emailTitle()
		card(c, func() {
			ui.Text(c, title).FontSize(17).Bold()
			ui.Text(c, note).FontSize(13).TextColor(c.Theme().TextMuted)
			a.renderSignInWay(c)
			a.renderEmailForm(c)
		})
		return
	}
	card(c, func() {
		ui.Text(c, title).FontSize(17).Bold()
		a.renderSignInWay(c)
		a.accountInput(c, "acct-user", tr("用户名"), &a.acctUserDraft, tr("3–32 位小写字母、数字或 . _ -"), false)
		pass := a.accountInput(c, "acct-pass", tr("密码"), &a.acctPassDraft, tr("至少 8 位"), true)
		a.accountMessages(c)
		label := action
		if a.acctBusy {
			label = tr("请稍候…")
		}
		if pillButton(c.Key("acct-submit"), label, true, 48).FillWidth().Clicked() || pass.Submitted() {
			a.submitAccount(a.acctSignupMode)
		}
		if pillButton(c.Key("acct-switch"), switchLabel, false, 36).FillWidth().Clicked() {
			a.acctSignupMode, a.acctErr, a.acctNote = !a.acctSignupMode, "", ""
		}
		a.renderOAuthButtons(c)
		if !a.acctSignupMode && pillButton(c.Key("acct-forgot"), tr("忘记密码？用恢复码重设"), false, 36).FillWidth().Clicked() {
			a.acctResetMode, a.acctErr, a.acctNote = true, "", ""
		}
	})
}

func (a *App) renderPasswordResetForm(c *ui.Context) {
	t := c.Theme()
	card(c, func() {
		ui.Text(c, tr("重设密码")).FontSize(17).Bold()
		ui.Text(c, tr("AnyRemote 账号没有邮箱，忘记密码要用注册时抄下的恢复码。")).FontSize(13).TextColor(t.TextMuted)
		a.accountInput(c, "acct-rs-user", tr("用户名"), &a.acctUserDraft, "", false)
		a.accountInput(c, "acct-rs-code", tr("恢复码"), &a.acctRecoveryDraft, "XXXX-XXXX-XXXX-XXXX-XXXX-XXXX", false)
		pass := a.accountInput(c, "acct-rs-pass", tr("新密码"), &a.acctNewPassDraft, tr("至少 8 位"), true)
		a.accountMessages(c)
		label := tr("重设密码")
		if a.acctBusy {
			label = tr("请稍候…")
		}
		if pillButton(c.Key("acct-rs-submit"), label, true, 48).FillWidth().Clicked() || pass.Submitted() {
			a.submitPasswordReset()
		}
		if pillButton(c.Key("acct-rs-back"), tr("返回登录"), false, 36).FillWidth().Clicked() {
			a.acctResetMode, a.acctErr = false, ""
		}
	})
}

// renderMacSignIn is the signed-out account on a Mac: the home page with the big buttons, or behind
// it sign in, sign up or reset the password, in one narrow form; switching between them is a link, not
// a button of its own. close, if set, is the header's ✕.
func (a *App) renderMacSignIn(c *ui.Context, close func()) {
	t := c.Theme()
	a.loadProviders()
	if a.acctUserDraft == "" {
		a.acctUserDraft = a.settings.AccountUser
	}
	home := a.signInHome(c)
	title, action, note := tr("登录 AnyRemote"), tr("登录"), tr("同一账号里的电脑和手机不用配对码，第一次连接在电脑上点允许就行。")
	email := a.emailForm()
	asking := a.askingNewWay()
	switch {
	case asking:
		title = tr("以前用过 AnyRemote 吗？")
	case a.acctUseExisting:
		title = tr("用原来的方式登录")
	case home:
		title = tr("登录")
	case email:
		title, note = a.emailTitle()
	case a.acctResetMode:
		title, action, note = tr("重设密码"), tr("重设密码"), tr("账号没有邮箱，忘记密码要用注册时抄下的恢复码。")
	case a.acctSignupMode:
		title, action, note = tr("注册 AnyRemote 账号"), tr("注册并登录"), tr("注册后会给你一个恢复码，忘记密码时要用它。")
	}
	// Behind the home page, the way back to it; the email pages that went somewhere have their own.
	back := asking || a.acctUseExisting || !home && a.signInMore && len(a.signInWays(c)) > 0
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		if back {
			b := ui.ButtonBase(c.Key("signin-back")).Size(26, 26).Radius(13).Center().Label(tr("返回")).Tooltip(tr("返回")).FocusRing(false).Margin(0, 0, 0, -6)
			if b.Hovered() {
				b.Background(t.Text.Alpha(0.08))
			}
			b.Children(func() { sf(c, "chevron.left", svgChevronLeft, 13).Color(t.Text.Alpha(0.7)) })
			if b.Clicked() && !a.acctBusy {
				a.cancelOAuth()
				if a.acctUseExisting {
					a.acctUseExisting = false // back to the question
				} else {
					a.forgetNewWay()
				}
				a.signInMore, a.acctResetMode, a.acctErr, a.acctNote = false, false, "", ""
				a.emailSent, a.emailUnverified = "", false
			}
		}
		ui.Text(c, title).FontSize(20).FontWeight(700).Grow(1).MinWidth(0)
		if close != nil {
			b := ui.ButtonBase(c.Key("signin-close")).Size(26, 26).Radius(13).Center().Label(tr("取消")).Tooltip(tr("关闭")).FocusRing(false).
				Background(t.Text.Alpha(0.07))
			if b.Hovered() {
				b.Background(t.Text.Alpha(0.13))
			}
			b.Children(func() { sf(c, "xmark", svgClose, 10).Color(t.Text.Alpha(0.7)) })
			if b.Clicked() {
				close()
			}
		}
	})
	if asking {
		if a.askingNewWay() { // 返回 may just have dropped it
			a.renderNewWay(c)
		}
		return
	}
	if a.acctUseExisting {
		ui.Text(c, fmt.Sprintf(tr("登录后，%s 也会绑上，以后两种方式都能用。"), providerName(a.acctNewWay.Provider))).
			FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted).FillWidth()
	}
	if home {
		a.renderSignInHome(c)
		return
	}
	ui.Text(c, note).FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted).FillWidth()
	ui.Box(c).Height(6)
	a.renderSignInWay(c)
	if email {
		a.renderEmailForm(c)
		return
	}

	field := func(key, placeholder string, v *string, password bool) ui.Element {
		in := macField(c, ui.TextInput(c.Key(key), v).Autocorrect(false).Capitalize(ui.CapitalizeNone).
			Placeholder(placeholder).Label(placeholder)).Height(30).FillWidth()
		if password {
			in = in.Password()
		}
		return in
	}
	var last ui.Element
	field("acct-user", tr("用户名"), &a.acctUserDraft, false)
	if a.acctResetMode {
		field("acct-rs-code", tr("恢复码"), &a.acctRecoveryDraft, false)
		last = field("acct-rs-pass", tr("新密码（至少 8 位）"), &a.acctNewPassDraft, true)
	} else {
		ph := tr("密码")
		if a.acctSignupMode {
			ph = tr("密码（至少 8 位）")
		}
		last = field("acct-pass", ph, &a.acctPassDraft, true)
	}
	if a.acctSignupMode && !a.acctResetMode {
		ui.Text(c, tr("用户名是 3–32 位小写字母、数字或 . _ -")).FontSize(11.5).TextColor(t.TextMuted).Padding(0, 2)
	}
	if a.acctErr != "" {
		ui.Text(c, a.acctErr).FontSize(12).TextColor(t.Danger).Padding(0, 2)
	}
	if a.acctNote != "" {
		ui.Text(c, a.acctNote).FontSize(12).TextColor(t.Success).Padding(0, 2)
	}
	ui.Box(c).Height(4)
	label := action
	if a.acctBusy {
		label = tr("请稍候…")
	}
	btn := macButton(c.Key("acct-submit"), label, true).Height(32).Radius(8).FillWidth()
	if (btn.Clicked() || last.Submitted()) && !a.acctBusy {
		if a.acctResetMode {
			a.submitPasswordReset()
		} else {
			a.submitAccount(a.acctSignupMode)
		}
	}
	if !a.acctResetMode && len(a.signInWays(c)) == 0 {
		a.renderOAuthButtons(c)
	}
	ui.Box(c).Height(6)
	link := func(key, text string) bool { return macLink(c, key, text) }
	ui.Row(c).AlignSelf(ui.Center).Gap(6).AlignItems(ui.Center).Children(func() {
		switch {
		case a.acctResetMode:
			if link("acct-rs-back", tr("返回登录")) {
				a.acctResetMode, a.acctErr, a.acctNote = false, "", ""
			}
		case a.acctSignupMode:
			ui.Text(c, tr("已有账号？")).FontSize(12.5).TextColor(t.TextMuted)
			if link("acct-switch", tr("登录")) {
				a.acctSignupMode, a.acctErr, a.acctNote = false, "", ""
			}
		default:
			if link("acct-switch", tr("注册账号")) {
				a.acctSignupMode, a.acctErr, a.acctNote = true, "", ""
			}
			ui.Text(c, "·").FontSize(12.5).TextColor(t.TextMuted)
			if link("acct-forgot", tr("忘记密码？")) {
				a.acctResetMode, a.acctErr, a.acctNote = true, "", ""
			}
		}
	})
}

// macLink is a small accent-colored text link, the Mac way to offer a side path.
