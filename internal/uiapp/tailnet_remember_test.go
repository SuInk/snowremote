package uiapp

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/tailnet"
)

func TestTailnetLoginBrowserFallback(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.page = navDevices
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.FailOpenURL(errors.New("no browser"))
	a.tn.wantLogin = true
	const loginURL = "https://example.org/tailnet-login"
	a.tn.status = tailnet.Status{State: tailnet.StateNeedsLogin, AuthURL: loginURL}
	if !pump(t, tt, time.Second, func() bool {
		return tt.HasText("无法打开浏览器，请复制登录链接手动打开。")
	}) {
		t.Fatalf("missing Tailscale browser error (launches %d, waiting %v, page %v)", len(tt.OpenedURLs()), a.tn.wantLogin, a.tn.page != nil)
	}
	if err := tt.Click("复制登录链接"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, time.Second, func() bool { return tt.Clipboard() == loginURL }) || len(tt.OpenedURLs()) != 1 {
		t.Fatal("expected one launch and a manual copy of the Tailscale URL")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.tn.wantLogin || a.tn.page != nil || tt.HasText("复制登录链接") {
		t.Fatal("cancel left the Tailscale login page open")
	}
}

// TestTailnetAccountShownWhileStarting: the Tailscale account signed in before shows at once, not
// 登录, while the built-in node starts.
func TestTailnetAccountShownWhileStarting(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.settings.TailnetOn = true
	a.settings.TailnetLogin = "someone@github"
	a.page = navDevices
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	tt.Frame()
	if !tt.HasText("someone@github") {
		t.Fatalf("account not shown while starting; texts: %v", tt.Texts())
	}
	a.settings.TailnetOn = false
	tt.Frame()
	if tt.HasText("someone@github") {
		t.Fatalf("account shown with Tailscale off; texts: %v", tt.Texts())
	}
}

// TestTailnetLoginRemindsAnyRemote: after finishing Tailscale sign-in without a SnowRemote account,
// the app prompts the user to also sign in to SnowRemote for auth-free connections.
func TestTailnetLoginRemindsAnyRemote(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.page = navDevices
	a.tn.wantLogin = true
	a.noteTailnetStatus(tailnet.Status{State: tailnet.StateRunning, Tailnet: "me@github"}, false)

	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.Frame()
	if !tt.HasText("Tailscale 已登录，顺便登录 SnowRemote 吗？") {
		t.Fatalf("expected SnowRemote reminder dialog; texts: %v", tt.Texts())
	}
	if err := tt.Click("登录 SnowRemote"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.signInOpen || a.tn.remindAnyRemote {
		t.Fatalf("signInOpen=%v remindAnyRemote=%v, want true/false", a.signInOpen, a.tn.remindAnyRemote)
	}
}
