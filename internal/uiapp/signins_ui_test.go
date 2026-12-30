package uiapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
)

// 账号 lists the account's sign-ins: this Mac's, marked 本机, with how it signed in.
func TestMacSignInHistory(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.settings.AccountService = "http://127.0.0.1:1"
	self := a.authStore.Identity().DeviceID
	if err := a.acct.Restore(accountsession.Saved{ServiceURL: a.settings.AccountService, AccountID: "acct", DeviceID: self, RefreshToken: "r", Username: "alice"}); err != nil {
		t.Fatal(err)
	}
	a.acctStatus = accountsession.Status{AccountID: "acct", DeviceID: self, DeviceStatus: account.StatusActive, Identities: []account.IdentitySummary{{Provider: account.ProviderPassword, Username: "alice"}}}
	a.acctFetchedAt = time.Now()
	a.acctSignIns = []account.SignIn{{At: time.Now(), DeviceID: self, ThisDevice: true, Provider: account.ProviderPassword}}
	a.page = navAccount
	tt := ui.NewTesterWith(a.View, 1120, 900, ui.TesterOptions{})
	tt.SetScale(2)
	// The history and the ways not bound yet are on pages of their own; nothing is folded.
	if !pump(t, tt, 5*time.Second, func() bool {
		return tt.HasText("登录方式") && tt.HasText("登录记录") && tt.HasText("注销账号…")
	}) {
		t.Fatalf("no account page; texts: %v", tt.Texts())
	}
	if tt.HasText("高级") || tt.HasText("GitHub") {
		t.Fatalf("something folded, or an unbound sign-in listed; texts: %v", tt.Texts())
	}
	snap(t, tt, "desktop_account_anyremote.png")
	if err := tt.Click("登录记录"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 2*time.Second, func() bool {
		return tt.HasText("返回 SnowRemote 账号") || tt.HasText("SnowRemote 账号") && a.prefsSub == "signins"
	}) {
		t.Fatalf("no sign-in history; texts: %v", tt.Texts())
	}
	if len(a.acctSignIns) != 1 || !a.acctSignIns[0].ThisDevice || !tt.HasText("用户名密码") {
		t.Fatalf("sign-ins %+v; texts: %v", a.acctSignIns, tt.Texts())
	}
	snap(t, tt, "desktop_account_signins.png")
}

func TestSignInWhen(t *testing.T) {
	now := time.Date(2026, 12, 6, 22, 0, 0, 0, time.Local)
	for at, want := range map[time.Time]string{
		time.Date(2026, 12, 6, 9, 5, 0, 0, time.Local):  "今天 09:05",
		time.Date(2026, 12, 5, 23, 0, 0, 0, time.Local): "昨天 23:00",
		time.Date(2026, 3, 1, 8, 0, 0, 0, time.Local):   "3月1日 08:00",
		time.Date(2025, 3, 1, 8, 0, 0, 0, time.Local):   "2025年3月1日 08:00",
	} {
		if got := signInWhen(at, now); got != want {
			t.Errorf("signInWhen(%v) = %q, want %q", at, got, want)
		}
	}
}
