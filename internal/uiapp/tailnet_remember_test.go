package uiapp

import (
	"testing"

	"github.com/egoist/mygo/ui"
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
