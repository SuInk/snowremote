package uiapp

import (
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/accountsession"
)

// The account at the foot of the sidebar opens a menu and goes nowhere by itself.
// ANYREMOTE_PREVIEW_MENU=<path> keeps pictures of it, <path>-signed-out.png and <path>-signed-in.png.
func TestAccountMenu(t *testing.T) {
	a, _, tt := macApp(t)
	tt.SetSize(1000, 700)
	a.deviceSel = "all"
	open := func() {
		t.Helper()
		tt.Frame()
		var r ui.Rect
		ok := false
		for _, s := range []string{"可被连接", "仅局域网", "需授权"} { // by this Mac's permissions
			if !ok {
				r, ok = tt.Find(thisComputerName() + " · " + s)
			}
		}
		if !ok {
			t.Fatalf("no account row; texts: %v", tt.Texts())
		}
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
	}
	picture := func(state string) {
		t.Helper()
		out := os.Getenv("ANYREMOTE_PREVIEW_MENU")
		if out == "" {
			return
		}
		f, err := os.Create(out + state + ".png")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_ = png.Encode(f, tt.Image())
	}

	open()
	if a.signInOpen || a.page == navPreferences || !a.showingAllDevices() || !tt.HasText("语言") || tt.HasText("退出登录") {
		t.Fatalf("signed out: page %v, texts: %v", a.page, tt.Texts())
	}
	picture("-signed-out")
	tt.Key(0, ui.KeyDown) // the first item, 登录… (the page has one too)
	tt.Key(0, ui.KeyEnter)
	if tt.Frame(); !a.signInOpen {
		t.Fatal("登录… opened nothing")
	}
	a.signInOpen = false

	// On Tailscale alone: signed in, so nothing says 登录…; its account opens Tailscale's page, which
	// has the AnyRemote account under its own name.
	a.settings.TailnetOn, a.settings.TailnetLogin = true, "SuInk@github"
	open()
	if !tt.HasText("Tailscale 账号") || tt.HasText("登录…") {
		t.Fatalf("on Tailscale; texts: %v", tt.Texts())
	}
	saveSnap(t, tt, "account_menu_tailscale.png")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tt.Frame(); a.signInOpen || a.page != navPreferences || a.prefsSub != "tailscale" || !tt.HasText("AnyRemote 账号（可选）") {
		t.Fatalf("Tailscale 账号: page %v %q, texts: %v", a.page, a.prefsSub, tt.Texts())
	}
	saveSnap(t, tt, "account_tailscale_page.png")
	a.settings.TailnetOn, a.settings.TailnetLogin = false, ""
	a.page, a.prefsSub = navDevices, ""

	a.settings.AccountService = "http://127.0.0.1:1" // nothing listens
	if err := a.acct.Restore(accountsession.Saved{ServiceURL: a.settings.AccountService, AccountID: "acct", RefreshToken: "r", Username: "alice"}); err != nil {
		t.Fatal(err)
	}
	a.acctStatus.Name = "SuInk@github"
	open()
	if !tt.HasText("账号与设备") || !tt.HasText("退出登录") {
		t.Fatalf("signed in; texts: %v", tt.Texts())
	}
	picture("-signed-in")
	a.prefsSub = "host"
	for range 3 { // past 账号与设备 and 这台 Mac (the gear beside is 设置 too)
		tt.Key(0, ui.KeyDown)
	}
	tt.Key(0, ui.KeyEnter)
	if tt.Frame(); a.page != navPreferences || a.prefsSub != "" {
		t.Fatalf("设置: page %v %q", a.page, a.prefsSub)
	}
}
