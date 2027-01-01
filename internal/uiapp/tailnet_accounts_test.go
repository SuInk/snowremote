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

// 账号 shows the one Tailscale account signed in to: a click opens its page, signing out asks first, and
// then there are Tailscale's own sign-in and a self-hosted server's.
func TestDesktopTailnetAccount(t *testing.T) {
	a := newTestApp(t)
	var did []string
	file := filepath.Join(a.configDir, "tailnet-accounts.json")
	real := tailnetDo
	tailnetDo = func(_ *tailnet.Accounts, op, arg string) error {
		a.runUI(func() {
			did = append(did, op+" "+arg)
			if op == "remove" {
				_ = os.Remove(file)
				a.tn.accounts, a.tn.status = nil, tailnet.Status{State: tailnet.StateNeedsLogin}
			}
		})
		return nil
	}
	t.Cleanup(func() { tailnetDo = real })

	a.simulateMobile = false
	account := func(json string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(`{"active":"1","accounts":[`+json+`]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		a.tn.accounts = nil
	}
	account(`{"id":"1","login":"ming@example.com","name":"小明"}`)
	a.settings.TailnetOn, a.settings.TailnetLogin = true, "ming@example.com"
	a.tn.status = tailnet.Status{State: tailnet.StateRunning, Name: "snowremote-studio-a3f821", DNSName: "studio-2.example.ts.net", IPs: []string{"100.64.0.1"}, Peers: []tailnet.Peer{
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

	see("我的设备", "内置 Tailscale", "小明", "2 台在线")
	snap(t, tt, "desktop_accounts.png")

	a.settings.TailnetOn = false // its page, with the switch, is still there
	see("小明", "已关闭")
	a.settings.TailnetOn = true

	account(`{"id":"1","controlURL":"https://hs.example.com","login":"work","name":"公司"}`)
	see("公司", "hs.example.com · 2 台在线")
	snap(t, tt, "desktop_accounts_own.png")
	account(`{"id":"1","login":"ming@example.com","name":"小明"}`)

	see("小明", "2 台在线")
	click("小明")
	see("ming@example.com", "Tailscale 官方", "studio", "直连", "中继", "退出这个账号", "要换一个账号，先退出再登录。")
	see("本机节点", "studio-2", "100.64.0.1", "在 Tailscale 管理后台用名称或 IP 查找本机。")
	snap(t, tt, "desktop_tailnet_account.png")
	for label, want := range map[string]string{"复制名称": "studio-2", "复制 IP": "100.64.0.1"} {
		click(label)
		if got := tt.Clipboard(); got != want {
			t.Fatalf("%s copied %q, want %q", label, got, want)
		}
	}
	a.settings.TailnetOn = false
	tt.Frame()
	if tt.HasText("本机节点") {
		t.Fatal("showing a disabled node")
	}
	a.settings.TailnetOn = true
	tt.Frame()
	click("退出这个账号")
	see("退出这个 Tailscale 账号？")
	if len(did) > 0 {
		t.Fatalf("signed out without asking: %q", did)
	}
	snap(t, tt, "desktop_tailnet_signout_ask.png")
	click("退出")
	ran("remove 1")
	see("登录 Tailscale", "使用自建服务器")
	if a.settings.TailnetLogin != "" || a.prefsSub != "account" {
		t.Fatalf("remembers %q on %q", a.settings.TailnetLogin, a.prefsSub)
	}
	snap(t, tt, "desktop_tailnet_out.png")

	click("使用自建服务器")
	see("自建服务器", "请输入 Headscale 控制服务器地址，电脑与移动端需填写同一地址。")
	a.tn.ctrlDraft = "hs2.example.com/"
	tt.Frame()
	snap(t, tt, "desktop_tailnet_add.png")
	click("登录…")
	ran("add https://hs2.example.com")
	see("正在登录", "请在浏览器里完成登录…")
	if !a.tn.adding || a.prefsSub != "account" {
		t.Fatalf("adding %v on %q", a.tn.adding, a.prefsSub)
	}
	snap(t, tt, "desktop_tailnet_adding.png")
	click("取消")
	ran("cancel ")
	see("登录 Tailscale")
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

func TestLocalNodeHeadscale(t *testing.T) {
	defer english.Store(english.Swap(true))
	st := tailnet.Status{State: tailnet.StateRunning, Name: tailnet.Hostname("a-long-device-name-for-the-office-laptop", "test-device"), IPs: []string{"100.64.0.2"}}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		renderLocalNode(c, st, true)
	}, 360, 250, ui.TesterOptions{})
	tt.SetScale(2)
	tt.Frame()
	if !tt.HasText("Find this device by name or IP in the Headscale admin console.") {
		t.Fatalf("unexpected note: %v", tt.Texts())
	}
	snap(t, tt, "desktop_tailnet_node_en.png")
	if err := tt.Click("Copy Name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.Clipboard() != st.Name {
		t.Fatalf("incomplete hostname: %q", tt.Clipboard())
	}
}
