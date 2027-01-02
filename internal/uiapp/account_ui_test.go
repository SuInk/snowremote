package uiapp

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
	"anyremote/internal/discovery"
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

func TestMacSignInHomeAllWays(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.settings.AccountService = "http://127.0.0.1:1"
	p := &account.GitHubProvider{ClientID: "id", RedirectURI: "http://127.0.0.1:1/cb"}
	a.oauth.providers = &account.Providers{GitHub: p, Discord: p, X: p, Vercel: p, Passkey: true, Email: true,
		Google: true, GoogleClients: &account.GoogleClients{DesktopClientID: "g"}}
	a.oauth.providersAt = time.Now()
	a.page = navPreferences // 全部设备 has the same ways on the page itself
	tt := ui.NewTesterWith(a.View, 1120, 820, ui.TesterOptions{})
	tt.SetScale(2)
	a.openSignIn()
	tt.Frame()
	for _, s := range []string{"使用 通行密钥 登录", "使用 GitHub 登录", "使用 Google 登录"} {
		if _, ok := tt.Find(s); !ok {
			t.Fatalf("no %s; texts: %v", s, tt.Texts())
		}
	}
	if _, ok := tt.Find("用 Tailscale 登录"); ok {
		t.Fatal("Tailscale sign-in should be separate from the SnowRemote sign-in sheet")
	}
	github, _ := tt.Find("使用 GitHub 登录")
	google, _ := tt.Find("使用 Google 登录")
	if github.X != google.X || github.Y >= google.Y {
		t.Fatalf("GitHub %v, Google %v", github, google)
	}
	if tt.HasText("使用 Discord 登录") || tt.HasText("使用 Vercel 登录") {
		t.Fatalf("Discord or Vercel is offered to someone who never used it; texts: %v", tt.Texts())
	}
	snap(t, tt, "desktop_signin_home_all.png")
	if tt.HasText("用邮箱继续") {
		t.Fatal("email is offered on the home page")
	}
}

// TestMacSignInProvidersLoading: while the service hasn't said which ways it takes, and when it can't
// be asked, the sheet stays on its home page (places held, then 重试), never the password form.
func TestMacSignInProvidersLoading(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.settings.AccountService = "http://127.0.0.1:1" // nothing listens: the ask fails
	a.page = navDevices
	tt := ui.NewTesterWith(a.View, 1120, 820, ui.TesterOptions{})
	tt.SetScale(2)
	a.openSignIn()
	tt.Frame()
	noForm := func(when string) {
		t.Helper()
		for _, s := range []string{"忘记密码？", "没有账号？注册一个", "用户名"} {
			if tt.HasText(s) {
				t.Fatalf("%s: the password form shows (%s); texts: %v", when, s, tt.Texts())
			}
		}
	}
	if !a.oauth.loading {
		t.Fatal("providers not being asked")
	}
	noForm("loading")
	snap(t, tt, "desktop_signin_loading.png")
	if !pump(t, tt, 5*time.Second, func() bool { return tt.HasText("连不上账号服务") }) {
		t.Fatalf("no retry; texts: %v", tt.Texts())
	}
	noForm("failed")
	snap(t, tt, "desktop_signin_failed.png")
	// Not asked again on every frame.
	tt.Frame()
	if a.oauth.loading {
		t.Fatal("asked again without 重试")
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.oauth.loading && !a.oauth.providersFailed {
		t.Fatal("重试 didn't ask again")
	}
	noForm("retry")
}

// TestMacSignInOrderAndAccountPage: GitHub, Google and Passkey, in that order; and 设置 › 账号, signed out, is the same page, with no username or password, even
// before the service has said which ways it takes.
func TestMacSignInOrderAndAccountPage(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.settings.AccountService = "http://127.0.0.1:1"
	a.page = navAccount
	tt := ui.NewTesterWith(a.View, 1120, 820, ui.TesterOptions{})
	tt.SetScale(2)
	tt.Frame()
	for _, s := range []string{"忘记密码？", "用户名", "跨网搭配内置 Tailscale"} {
		if tt.HasText(s) {
			t.Fatalf("account page shows %s while loading; texts: %v", s, tt.Texts())
		}
	}
	p := &account.GitHubProvider{ClientID: "id", RedirectURI: "http://127.0.0.1:1/cb"}
	a.oauth.loading, a.oauth.providersFailed = false, false
	a.oauth.providers = &account.Providers{GitHub: p, Discord: p, Vercel: p, Passkey: true, Password: true,
		Google: true, GoogleClients: &account.GoogleClients{DesktopClientID: "g"}}
	a.oauth.providersAt = time.Now()
	tt.Frame()
	snap(t, tt, "desktop_account_signed_out.png")
	var ys []float32
	for _, s := range []string{"使用 GitHub 登录", "使用 Google 登录", "使用 通行密钥 登录"} {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %s; texts: %v", s, tt.Texts())
		}
		ys = append(ys, r.Y)
	}
	if !(ys[0] < ys[1] && ys[1] < ys[2]) {
		t.Fatalf("ways out of order: %v", ys)
	}
	if tt.HasText("忘记密码？") || tt.HasText("用户名") {
		t.Fatalf("account page shows the password form; texts: %v", tt.Texts())
	}
}

// TestMacSignInWithApple: with Apple's web sign-in on, Apple is the third way, before Passkey, and it opens Apple's page with the service's Services ID; the answer that comes
// back as a deep link for another sign-in is refused.
func TestMacSignInWithApple(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.settings.AccountService = "http://127.0.0.1:1"
	p := &account.GitHubProvider{ClientID: "id", RedirectURI: "http://127.0.0.1:1/cb"}
	a.oauth.providers = &account.Providers{GitHub: p, Discord: p, Passkey: true, Apple: true,
		AppleWeb: &account.GitHubProvider{ClientID: "net.0oq.anyremote.signin", RedirectURI: "https://auth.snowremote.com/v1/auth/apple/callback"},
		Google:   true, GoogleClients: &account.GoogleClients{DesktopClientID: "g"}}
	a.oauth.providersAt = time.Now()
	a.page = navAccount
	tt := ui.NewTesterWith(a.View, 1120, 820, ui.TesterOptions{})
	tt.SetScale(2)
	tt.Frame()
	var ys []float32
	for _, s := range []string{"使用 GitHub 登录", "使用 Google 登录", "使用 Apple 登录"} {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %s; texts: %v", s, tt.Texts())
		}
		ys = append(ys, r.Y)
	}
	if !(ys[0] < ys[1] && ys[1] < ys[2]) {
		t.Fatalf("ways out of order: %v", ys)
	}
	snap(t, tt, "desktop_signin_apple.png")
	if err := tt.Click("使用 Apple 登录"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, time.Second, func() bool { return len(tt.OpenedURLs()) > 0 })
	opened := tt.OpenedURLs()
	if len(opened) != 1 || !strings.HasPrefix(opened[0], "https://appleid.apple.com/auth/authorize?") || !strings.Contains(opened[0], "client_id=net.0oq.anyremote.signin") {
		t.Fatalf("opened %v", opened)
	}
	if u, err := url.Parse(opened[0]); err != nil || u.Query().Get("redirect_uri") != a.oauth.providers.AppleWeb.RedirectURI {
		t.Fatal("Apple must return to the callback advertised by the account service")
	}
	a.HandleOpenURL("snowremote://auth/apple?id_token=x.y.z&state=someone-else")
	tt.Frame()
	if a.signedIn() || a.oauth.busy != "" {
		t.Fatalf("a stranger's answer: signed in %v, busy %q", a.signedIn(), a.oauth.busy)
	}
}

// The way used last stays in place, marked 上次使用; hidden ways (Discord, Vercel) stay hidden.
func TestMacLastSignInWayMarked(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.settings.AccountService = "http://127.0.0.1:1"
	a.settings.LastSignInWay = "google"
	p := &account.GitHubProvider{ClientID: "id", RedirectURI: "http://127.0.0.1:1/cb"}
	a.oauth.providers = &account.Providers{GitHub: p, Discord: p, Vercel: p, AppleWeb: p, Passkey: true,
		Google: true, GoogleClients: &account.GoogleClients{DesktopClientID: "g"}}
	a.oauth.providersAt = time.Now()
	a.page = navDevices
	tt := ui.NewTesterWith(a.View, 1120, 820, ui.TesterOptions{})
	tt.SetScale(2)
	a.openSignIn()
	tt.Frame()
	last, ok := tt.Find("使用 Google 登录")
	first, found := tt.Find("使用 GitHub 登录")
	if !ok || !found || last.Y <= first.Y || !tt.HasText("上次使用") || !tt.HasText("同一账号设备自动互信") {
		t.Fatalf("Google %v, GitHub %v; texts: %v", last, first, tt.Texts())
	}
	if tt.HasText("使用 Discord 登录") || tt.HasText("使用 Vercel 登录") {
		t.Fatal("Discord or Vercel is offered")
	}
	snap(t, tt, "desktop_signin_last.png")

	previous := english.Load()
	defer english.Store(previous)
	setShownLanguage("en")
	tt.Frame()
	if !tt.HasText("Last used") || !tt.HasText("Sign in with Google") {
		t.Fatalf("missing English sign-in labels: %v", tt.Texts())
	}
	snap(t, tt, "desktop_signin_last_en.png")
}

// On Tailscale alone, 设置 in a narrow window shows it as signed in; 管理… opens Tailscale's page, which
// still offers the SnowRemote account.
func TestAccountRowOffersSignInOnTailscale(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.settings.TailnetOn, a.settings.TailnetLogin = true, "me@example.com"
	if !a.tailnetSignedIn() {
		t.Fatal("not on Tailscale")
	}
	a.OpenPreferences()
	tt := ui.NewTesterWith(a.View, 420, 820, ui.TesterOptions{}) // narrow: the account is a row on the page
	tt.SetScale(2)
	tt.Frame()
	if tt.HasText("登录…") {
		t.Fatalf("asks to sign in while signed in; texts: %v", tt.Texts())
	}
	if err := tt.Click("管理…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("登录…"); err != nil || !tt.HasText("登录 SnowRemote") {
		t.Fatalf("no sign-in: %v; texts: %v", err, tt.Texts())
	}
	if tt.Frame(); !a.signInOpen {
		t.Fatal("登录… opened nothing")
	}
}

func TestAccountServiceMigration(t *testing.T) {
	a := &App{}
	for _, service := range []string{"", account.LegacyService, account.DefaultService} {
		a.settings.AccountService = service
		if a.accountService() != "https://snowremote.com" || a.legalSite() != a.accountService() {
			t.Errorf("official service %q did not migrate", service)
		}
		if a.messageScope() != "https://anyremote.0oq.net\x00guest" {
			t.Fatal("lost access to the original feedback inbox")
		}
	}
	a.settings.AccountService = "https://self.example.org"
	if a.accountService() != a.settings.AccountService || a.messageScope() != a.settings.AccountService+"\x00guest" {
		t.Fatal("custom service must retain its separate inbox")
	}
}
