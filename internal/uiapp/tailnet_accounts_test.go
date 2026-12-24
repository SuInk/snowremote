package uiapp

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/tailnet"
)

// 账号 lists the Tailscale and Headscale accounts signed in to: a click on another uses it, ⓘ opens
// its page, 添加账号 takes Tailscale's own sign-in or a Headscale address, and signing out asks first.
func TestDesktopTailnetAccounts(t *testing.T) {
	var did []string
	real := tailnetDo
	tailnetDo = func(_ *tailnet.Accounts, op, arg string) error { did = append(did, op+" "+arg); return nil }
	t.Cleanup(func() { tailnetDo = real })

	a := newTestApp(t)
	a.simulateMobile = false
	if err := os.WriteFile(filepath.Join(a.configDir, "tailnet-accounts.json"), []byte(`{"active":"1","accounts":[
		{"id":"1","login":"ming@example.com","name":"小明"},
		{"id":"b","controlURL":"https://hs.example.com","login":"work","name":"公司"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a.settings.TailnetOn, a.settings.TailnetLogin = true, "ming@example.com"
	a.tn.status = tailnet.Status{State: tailnet.StateRunning, Peers: []tailnet.Peer{
		{Name: "studio", IPs: []string{"100.64.0.2"}, Online: true, Path: "direct"},
		{Name: "phone", IPs: []string{"100.64.0.3"}, Online: true, Path: "derp"}}}
	a.page, a.prefsSub = navPreferences, "account"
	tt := ui.NewTesterWith(a.View, 1120, 900, ui.TesterOptions{})
	tt.SetScale(2)
	see := func(want ...string) {
		t.Helper()
		if !pump(t, tt, 2*time.Second, func() bool {
			return !slices.ContainsFunc(want, func(w string) bool { return !tt.HasText(w) })
		}) {
			t.Fatalf("want %q; texts: %v", want, tt.Texts())
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v; texts: %v", label, err, tt.Texts())
		}
		tt.Frame()
	}
	ran := func(want string) {
		t.Helper()
		if !pump(t, tt, 2*time.Second, func() bool { return len(did) == 1 }) || did[0] != want {
			t.Fatalf("did %q, want %q", did, want)
		}
		did = nil
	}

	see("在外面也能连上这台电脑", "Tailscale · 2 台在线", "Headscale · hs.example.com", "添加账号", "AnyRemote 账号（可选）")
	snap(t, tt, "desktop_accounts.png")

	click("小明 详情")
	see("ming@example.com", "Tailscale 官方", "studio", "直连", "中继", "退出这个账号")
	snap(t, tt, "desktop_tailnet_account.png")
	click("退出这个账号")
	see("退出这个 Tailscale 账号？")
	if len(did) > 0 {
		t.Fatalf("signed out without asking: %q", did)
	}
	snap(t, tt, "desktop_tailnet_signout_ask.png")
	click("取消")
	click("返回 账号")

	see("公司")
	click("公司")
	ran("use b")
	if a.settings.TailnetLogin != "work" {
		t.Errorf("remembers %q as signed in", a.settings.TailnetLogin)
	}

	click("添加账号")
	see("或者用自己的 Headscale", "手机和电脑要填同一个。")
	snap(t, tt, "desktop_tailnet_add.png")
	a.tn.ctrlDraft = "hs2.example.com/"
	tt.Frame()
	hs, _ := tt.Find("手机和电脑要填同一个。") // the second 登录… is in the card above it
	add, ok := tt.Find("登录…")
	if !ok {
		t.Fatal("no 登录…")
	}
	tt.ClickAt(add.X+add.W/2, hs.Y-30)
	tt.Frame()
	ran("add https://hs2.example.com")
	see("正在添加账号", "请在浏览器里完成登录…")
	if !a.tn.adding || a.prefsSub != "account" {
		t.Fatalf("adding %v on %q", a.tn.adding, a.prefsSub)
	}
	snap(t, tt, "desktop_tailnet_adding.png")
	click("取消")
	ran("cancel ")
	see("添加账号")
}

// 关于's update button is plain text until there is a newer version, and pressing either answers.
func TestUpdateButton(t *testing.T) {
	newer, clicks := "", 0
	a := newTestApp(t)
	a.simulateMobile = false
	a.desktop = true
	tt := ui.NewTesterWith(func(c *ui.Context) {
		groupedCard(c, func() {
			macSettingRow(c, "版本 0.2.7", "已是最新版本", func() {
				if updateButton(c, newer) {
					clicks++
				}
			})
		})
	}, 640, 80, ui.TesterOptions{})
	tt.SetScale(2)
	for i, want := range []string{"检查更新", "更新"} {
		if i == 1 {
			newer = "0.2.8"
		}
		tt.Frame()
		snap(t, tt, fmt.Sprintf("desktop_update_button_%d.png", i))
		if err := tt.Click(want); err != nil {
			t.Fatal(err)
		}
		if tt.Frame(); clicks != i+1 {
			t.Fatalf("%s: %d clicks", want, clicks)
		}
	}
}
