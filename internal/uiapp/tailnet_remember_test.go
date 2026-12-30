package uiapp

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/tailnet"
)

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

// TestTailnetLoginRemindsAnyRemote: after finishing Tailscale sign-in without an AnyRemote account,
// the app prompts the user to also sign in to AnyRemote for auth-free connections.
func TestTailnetLoginRemindsAnyRemote(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.page = navDevices
	a.tn.wantLogin = true
	a.noteTailnetStatus(tailnet.Status{State: tailnet.StateRunning, Tailnet: "me@github"}, false)

	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.Frame()
	if !tt.HasText("Tailscale 已登录，顺便登录 AnyRemote 吗？") {
		t.Fatalf("expected AnyRemote reminder dialog; texts: %v", tt.Texts())
	}
	if err := tt.Click("登录 AnyRemote"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.signInOpen || a.tn.remindAnyRemote {
		t.Fatalf("signInOpen=%v remindAnyRemote=%v, want true/false", a.signInOpen, a.tn.remindAnyRemote)
	}
}
