package uiapp

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/discovery"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

func TestAccountPageRenders(t *testing.T) {
	a := newTestApp(t)
	a.page = navAccount
	if img := ui.Render(a.View, 390, 844, 2); img == nil || img.Bounds().Dx() == 0 {
		t.Fatal("signed-out account page did not render")
	}
	self := a.authStore.Identity().DeviceID
	a.settings.AccountService = "http://127.0.0.1:1" // nothing listens: refreshes fail quietly
	if err := a.acct.Restore(accountsession.Saved{ServiceURL: a.settings.AccountService, AccountID: "acct", RefreshToken: "r", Username: "alice"}); err != nil {
		t.Fatal(err)
	}
	a.acctStatus = accountsession.Status{AccountID: "acct", DeviceID: self, DeviceStatus: account.StatusActive, Devices: []account.AccountDevice{
		{DeviceID: self, Name: "This Mac", Platform: "mac", IsSelf: true},
		{DeviceID: "0123456789abcdef", Name: "Studio", Platform: "mac"},
		{DeviceID: "fedcba9876543210", Name: "Old Mac", Platform: "mac", LastSeen: 1},
		{DeviceID: "1111222233334444", Name: "iPhone", Platform: "ios"},
	}}
	a.discovered = []discovery.DiscoveredHost{{Host: protocol.HostInfo{HostID: "0123456789abcdef"}, Endpoint: "100.64.0.9:7890", Source: "tailscale"}}
	a.acctFetchedAt = time.Now()
	for _, pg := range []navPage{navAccount, navDevices} {
		a.page = pg
		if img := ui.Render(a.View, 390, 844, 2); img == nil || img.Bounds().Dx() == 0 {
			t.Fatalf("signed-in page %d did not render", pg)
		}
	}
	devs := a.accountDevices()
	ep, via := a.accountDeviceEndpoint(devs[1])
	if via != "Tailscale" || ep != "100.64.0.9:7890" {
		t.Fatalf("an account computer on the tailnet should be reached there: %q %q", ep, via)
	}
	if ep, _ := a.accountDeviceEndpoint(devs[2]); ep != "" {
		t.Fatal("an offline device has no endpoint")
	}
	if devs[3].isComputer() {
		t.Fatal("a phone is not a computer")
	}
	// The account's computers are listed once in the 电脑 list, as the account's, not again as a nearby computer.
	if !a.onAccount("0123456789abcdef") || a.onAccount(self) || a.onAccount("9999999999999999") {
		t.Fatal("onAccount should hold for the account's other devices only")
	}
	a.acctStatus.DeviceStatus = account.StatusPending
	a.acctStatus.ApprovalCode = "07"
	a.page = navAccount
	if img := ui.Render(a.View, 390, 844, 2); img == nil {
		t.Fatal("pending page did not render")
	}
	if a.onAccount("0123456789abcdef") {
		t.Fatal("not let in yet: no device counts as on the account")
	}
}

func testAccountService(t *testing.T) string {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	srv := httptest.NewServer(nil)
	t.Cleanup(srv.Close)
	srv.Config.Handler = account.NewAPI(account.NewService(account.NewMemoryStore(), account.Config{Issuer: srv.URL, SigningKey: key}))
	return srv.URL
}

// The Mac registers from the account page; its embedded host (same identity) takes the chain, so a
// phone on the account connects automatically without a pairing code, and one it removes is turned away.
func TestMacAccountPhoneConnectsUntilRemoved(t *testing.T) {
	svc := testAccountService(t)
	dir := t.TempDir()
	a, err := New(Options{ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.cleanup)
	a.settings.AccountService = svc

	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Shutdown() })
	if srv.HostInfo().HostID != a.authStore.Identity().DeviceID {
		t.Fatalf("host %s and app %s are different devices", srv.HostInfo().HostID, a.authStore.Identity().DeviceID)
	}
	srv.SetAccountOnly(true) // as the app's own host: only the account's devices
	a.localHost = srv
	endpoint := fmt.Sprintf("127.0.0.1:%d", srv.Port())

	// Register on the account page.
	a.page = navAccount
	tt := ui.NewTesterWith(a.View, 1000, 1400, ui.TesterOptions{})
	tt.SetScale(2)
	if !pump(t, tt, 2*time.Second, func() bool { return tt.HasText("注册账号") }) {
		t.Fatalf("form: %v", tt.Texts())
	}
	_ = tt.Click("注册账号")
	pump(t, tt, 300*time.Millisecond, func() bool { return tt.HasText("注册并登录") })
	a.acctUserDraft, a.acctPassDraft = "Mac-Owner", "correct horse"
	if err := tt.Click("注册并登录"); err != nil {
		t.Fatal(err)
	}
	// afterSignIn starts a refresh. Wait for it to finish before adding the phone,
	// since refreshAccount coalesces calls while a request is in flight.
	if !pump(t, tt, 10*time.Second, func() bool {
		return !a.acctBusy && !a.acctLoading && a.accountActive() && srv.IsAccountDevice(a.authStore.Identity().DeviceID)
	}) {
		t.Fatalf("registration failed: %q", a.acctErr)
	}
	if tt.HasText("请抄下恢复码") {
		t.Fatal("registration showed a recovery code")
	}
	if !strings.Contains(a.acctVault.Load(), "refresh_token") {
		t.Fatal("sign-in not kept")
	}

	// A phone signs in and joins on its own; once the Mac re-reads the account, its host knows it.
	phoneStore, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	phone := &accountsession.Session{Store: phoneStore, DeviceName: "iPhone", Platform: "ios"}
	st, err := phone.SignIn(svc, "mac-owner", "correct horse")
	if err != nil || st.DeviceStatus != account.StatusActive {
		t.Fatalf("phone: %+v %v", st, err)
	}
	a.refreshAccount()
	if !pump(t, tt, 5*time.Second, func() bool { return !a.acctLoading && srv.IsAccountDevice(phoneStore.Identity().DeviceID) }) {
		t.Fatalf("host never learned of the phone (err %q)", a.acctErr)
	}
	// An active device on the same account connects without a separate approval or PIN.
	srv.SetPairingApprover(func(context.Context, host.PairingRequest) bool {
		t.Error("requested approval for an active device on the same account")
		return false
	})
	for _, ask := range []bool{false, true} {
		cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: endpoint, Store: phoneStore, ForceTCP: true, AskApproval: ask})
		if err != nil {
			t.Fatalf("same-account phone (ask %v): %v", ask, err)
		}
		_ = cli.Close()
	}

	// The app restarts: the kept sign-in is picked up.
	b, err := New(Options{ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	b.settings.AccountService = svc
	if !b.signedIn() {
		t.Fatal("sign-in not restored")
	}
	b.cleanup()

	// After removal even a manual connection with a PIN must be refused by account policy.
	// An automatic retry could instead be blocked by the host disconnect alone.
	var row sideDevice
	for _, d := range a.desktopDevices() {
		if d.kind == devPhone && d.phone.id == phoneStore.Identity().DeviceID {
			row = d
		}
	}
	r, ok := a.removalOf(row)
	if !ok || len(r.accounts) != 1 {
		t.Fatalf("the account's phone can't be removed: %+v", r)
	}
	a.removeDevice(r)
	a.page = navAccount
	// Wait for the post-removal refresh to finish so it won't coalesce the
	// next refresh when the phone signs back in.
	if !pump(t, tt, 5*time.Second, func() bool {
		return !a.acctBusy && !a.acctLoading && !srv.IsAccountDevice(phoneStore.Identity().DeviceID)
	}) {
		t.Fatalf("removed phone still on the host's chain (err %q)", a.acctErr)
	}
	if _, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: endpoint, Store: phoneStore, PIN: srv.PIN(), ForceTCP: true, UserInitiated: true}); err == nil || !strings.Contains(err.Error(), "账号") {
		t.Fatalf("removed phone: want a refusal, got %v", err)
	}

	// Signing back in on the same phone restores access without a prompt.
	st, err = phone.SignIn(svc, "mac-owner", "correct horse")
	if err != nil || st.DeviceStatus != account.StatusActive {
		t.Fatalf("phone sign-in after removal: %v, status %q", err, st.DeviceStatus)
	}
	a.refreshAccount()
	if !pump(t, tt, 5*time.Second, func() bool {
		return !a.acctLoading && srv.IsAccountDevice(phoneStore.Identity().DeviceID)
	}) {
		t.Fatalf("phone did not rejoin the host's account: %q", a.acctErr)
	}
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: endpoint, Store: phoneStore, ForceTCP: true, UserInitiated: true, AskApproval: true})
	if err != nil {
		t.Fatalf("phone reconnect after sign-in: %v", err)
	}
	_ = cli.Close()

	// Signing out drops the chain from the host and forgets the sign-in.
	tt.SetSize(1000, 1800) // it is the last thing on the page
	tt.Frame()
	_ = tt.Click("退出登录")
	if !pump(t, tt, time.Second, func() bool { return tt.HasText("退出登录？") }) || !a.signedIn() {
		t.Fatalf("signing out should ask first; signed in %v, texts: %v", a.signedIn(), tt.Texts())
	}
	snap(t, tt, "desktop_signout_ask.png")
	_ = tt.Click("退出")
	if !pump(t, tt, 5*time.Second, func() bool { return !a.signedIn() && tt.HasText("登录 SnowRemote") }) {
		t.Fatalf("sign out; texts: %v", tt.Texts())
	}
	// The host's chain goes a moment after the sign-in.
	if !pump(t, tt, 5*time.Second, func() bool {
		return !srv.IsAccountDevice(a.authStore.Identity().DeviceID) && a.acctVault.Load() == ""
	}) {
		t.Fatal("chain or sign-in kept after signing out")
	}
}

// 全部设备's 登录… opens the sign-in as a sheet over the page; registering in it closes it.
func TestMacSignInIsADialog(t *testing.T) {
	svc := testAccountService(t)
	a := newTestApp(t)
	a.simulateMobile = false
	a.settings.AccountService = svc
	a.page = navDevices
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	a.openSignIn()
	if !pump(t, tt, time.Second, func() bool { return tt.HasText("登录 SnowRemote") && tt.HasText("注册账号") }) {
		t.Fatalf("no sign-in dialog; texts: %v", tt.Texts())
	}
	if a.page != navDevices || !a.signInOpen {
		t.Fatalf("page %v, dialog %v: the sign-in should be a sheet over 全部设备", a.page, a.signInOpen)
	}
	snap(t, tt, "desktop_signin_dialog.png")
	if err := tt.Click("注册账号"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, 300*time.Millisecond, func() bool { return tt.HasText("注册并登录") })
	a.acctUserDraft, a.acctPassDraft = "dialog-user", "correct horse"
	if err := tt.Click("注册并登录"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 10*time.Second, func() bool { return !a.signInOpen && a.signedIn() && !tt.HasText("请抄下恢复码") }) {
		t.Fatalf("after registering: dialog %v page %v err %q; texts: %v", a.signInOpen, a.page, a.acctErr, tt.Texts())
	}
}
