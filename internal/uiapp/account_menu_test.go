package uiapp

import (
	"image/png"
	"os"
	"slices"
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
				r, ok = tt.Find(s)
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

	// Tailscale stays active when the SnowRemote session ends.
	a.settings.TailnetOn, a.settings.TailnetLogin = true, "example@test"
	a.acct.OnSaved(nil)
	open()
	if !tt.HasText("SnowRemote 已退出") || !tt.HasText("登录 SnowRemote") || !a.tailnetSignedIn() || tt.HasText("Tailscale 账号") || tt.HasText("登录…") || !tt.HasText("反馈问题或建议") {
		t.Fatalf("on Tailscale; texts: %v", tt.Texts())
	}
	saveSnap(t, tt, "account_menu_tailscale.png")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown) // 设置
	tt.Key(0, ui.KeyDown) // 反馈问题或建议, under 设置
	tt.Key(0, ui.KeyEnter)
	if tt.Frame(); a.page != navPreferences || a.prefsSub != "feedback" {
		t.Fatalf("反馈: page %v %q, texts: %v", a.page, a.prefsSub, tt.Texts())
	}
	a.settings.TailnetOn, a.settings.TailnetLogin = false, ""
	a.page, a.prefsSub = navDevices, ""

	a.settings.AccountService = "http://127.0.0.1:1" // nothing listens
	if err := a.acct.Restore(accountsession.Saved{ServiceURL: a.settings.AccountService, AccountID: "acct", RefreshToken: "r", Username: "alice"}); err != nil {
		t.Fatal(err)
	}
	a.acctStatus.Name = "SuInk@github"
	open()
	if tt.HasText("账号与设备") || !tt.HasText("退出登录") {
		t.Fatalf("signed in; texts: %v", tt.Texts())
	}
	picture("-signed-in")
	a.prefsSub = "host"
	tt.Key(0, ui.KeyDown) // the first item (the gear beside is 设置 too)
	tt.Key(0, ui.KeyEnter)
	if tt.Frame(); a.page != navPreferences || a.prefsSub != "" {
		t.Fatalf("设置: page %v %q", a.page, a.prefsSub)
	}
}

// The admin console is offered to the accounts the service says may use it, and to nobody else; only a
// path on the service is ever opened.
func TestAdminConsoleEntry(t *testing.T) {
	a, tt := deskWithAway(t, false)
	a.settings.AccountService = "http://127.0.0.1:1"
	if err := a.acct.Restore(accountsession.Saved{ServiceURL: a.settings.AccountService, AccountID: "acct", RefreshToken: "r", Username: "alice"}); err != nil {
		t.Fatal(err)
	}
	a.acctStatus.Name = "alice"
	a.page, a.prefsSub = navPreferences, "account"
	tt.Frame()
	if tt.HasText("管理后台") {
		t.Fatal("offered to an account that may not use it")
	}
	for _, p := range []string{"https://evil.example/admin", ".evil.example/admin", "//evil.example"} {
		if a.acctStatus.AdminPath = p; a.adminConsoleURL() != "" {
			t.Fatalf("%q opens %s", p, a.adminConsoleURL())
		}
	}
	a.acctStatus.AdminPath = "/admin/login/github"
	tt.Frame()
	tt.Scroll(700, 500, 0, 360) // The admin row can be below the fold at 1200×760.
	tt.Frame()
	saveSnap(t, tt, "admin_entry_prefs.png")
	if err := tt.Click("管理后台"); err != nil {
		t.Fatal(err)
	}
	want := []string{"http://127.0.0.1:1/admin/login/github"}
	if got := tt.OpenedURLs(); !slices.Equal(got, want) {
		t.Fatalf("opened %v; texts: %v", got, tt.Texts())
	}

	a.page, a.prefsSub = navDevices, ""
	tt.Frame()
	r, ok := tt.Find("alice")
	if !ok {
		t.Fatalf("no account row; texts: %v", tt.Texts())
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	saveSnap(t, tt, "admin_entry_menu.png")
	if err := tt.Click("管理后台"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.OpenedURLs(); !slices.Equal(got, append(want, want...)) {
		t.Fatalf("from the menu: opened %v; texts: %v", got, tt.Texts())
	}
	a.acctStatus.AdminPath = ""
	if a.adminConsoleURL() != "" {
		t.Fatal("still offered")
	}
}
