package uiapp

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/discovery"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

// A Mac window too narrow for the sidebar is laid out as the iPhone app: 电脑 · 工作台 · 设置.
func TestNarrowWindowLikePhone(t *testing.T) {
	far := startHost(t, host.Config{FixedPIN: "246810"})
	a, mine, _ := macApp(t)
	tt := ui.NewTesterWith(a.View, 420, 860, ui.TesterOptions{Dark: true})
	tt.SetScale(2)
	pairAs(t, mine, fmt.Sprintf("127.0.0.1:%d", mine.Port()), "iPhone")
	ep := fmt.Sprintf("127.0.0.1:%d", far.Port())
	trustOn(t, a, ep, "246810")
	found := []discovery.DiscoveredHost{{Endpoint: ep, Source: "lan",
		Host: protocol.HostInfo{HostID: far.HostInfo().HostID, Hostname: "miku.local", HasGUI: true, OS: "darwin"}}}
	until := func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, tt, 6*time.Second, func() bool { a.discovered = found; return ok() }) {
			t.Fatalf("%s; page %d, banner %q; texts: %v", what, a.page, a.errorBanner, tt.Texts())
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v; texts: %v", label, err, tt.Texts())
		}
	}

	a.localHost = nil // both hosts are on 127.0.0.1 here, which the app refuses while it has its own
	a.page = navDevices
	until("电脑", func() bool {
		return tt.HasText("在线 1") && tt.HasText("miku.local") && tt.HasText("设置") && tt.HasText("工作台")
	})
	snap(t, tt, "phone_computers.png")

	// A card goes into the computer's desktop once connected; 断开连接 in its menu stops that. The
	// computer doesn't answer yet: on this machine it would be connected before the menu is open.
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	found[0].Endpoint = silent.Addr().String()
	until("the computer that doesn't answer", func() bool { return tt.HasText("miku.local") })
	click("miku.local")
	if !a.connecting || !a.wantDesktop || a.page != navDevices {
		t.Fatalf("the card did not head for the desktop: connecting %v, wantDesktop %v, page %d", a.connecting, a.wantDesktop, a.page)
	}
	until("the card connecting", func() bool { return tt.HasText("连接中") })
	if tt.HasText("取消") {
		t.Fatal("the card has a 取消 while connecting")
	}
	snap(t, tt, "phone_connecting.png")
	if err := tt.RightClick("miku.local"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("断开连接"); err != nil {
		t.Fatalf("%v; menu: %v", err, tt.Menu())
	}
	if a.connecting || a.wantDesktop || a.conn != nil {
		t.Fatal("断开连接 did not stop it")
	}
	found[0].Endpoint = ep

	click("工作台")
	until("工作台, not connected", func() bool {
		return a.conn == nil && tt.HasText("在线") && tt.HasText("添加应用") && tt.HasText("连接") && tt.HasText("添加服务器")
	})
	snap(t, tt, "phone_terminals_off.png")
	click("连接")
	until("connecting from 工作台 should stay there", func() bool {
		return a.conn != nil && a.page == navTerminals && tt.HasText("新建终端") && tt.HasText("添加应用")
	})
	if a.phoneTermOpen() || len(a.snapshot.Sessions) != 0 {
		t.Fatal("a terminal opened without being asked for")
	}
	snap(t, tt, "phone_terminals.png")

	// A new terminal opens over the list, without the tab bar; back keeps it running, and lists it.
	a.createAndOpenTerm("shell", "终端")
	until("the new terminal", func() bool { return a.termConn != nil && tt.HasText("执行") && !tt.HasText("设置") })
	snap(t, tt, "phone_terminal_open.png")

	// 执行 sends what is typed and the Enter key as a keyboard does, which is \r: read as it comes in.
	if runtime.GOOS != "windows" {
		dir := t.TempDir()
		ready, sent := filepath.Join(dir, "ready"), filepath.Join(dir, "sent")
		_, _ = a.termConn.Write([]byte(fmt.Sprintf("stty raw -echo; : >'%s'; head -c 3 >'%s'; stty sane\r", ready, sent)))
		until("the shell reading", func() bool { _, err := os.Stat(ready); return err == nil })
		a.termDraft = "ab"
		click("执行")
		var got []byte
		until("the line sent", func() bool { got, _ = os.ReadFile(sent); return len(got) == 3 })
		if string(got) != "ab\r" || a.termDraft != "" {
			t.Fatalf("执行 sent %q, left %q", got, a.termDraft)
		}
	}
	click("返回")
	listed := func() bool { return tt.HasText("运行中") || tt.HasText("空闲") } // busy starting, then at its prompt
	until("back to the list", func() bool { return !a.phoneTermOpen() && listed() && tt.HasText("设置") })

	// Not connected, it is still listed: one click connects and is back in it, not in the list.
	id := a.snapshot.Sessions[0].SessionID
	a.disconnectRemote()
	until("the terminal from last time", func() bool { return tt.HasText("添加应用") && tt.HasText("上次打开") && tt.HasText("连接") })
	snap(t, tt, "phone_terminals_last.png")
	click("上次打开")
	until("back in the terminal", func() bool { return a.termConn != nil && a.activeTermID == id && tt.HasText("执行") })
	click("返回")
	until("the list again", func() bool { return !a.phoneTermOpen() && listed() })
	a.endTerminal(id)
	until("ending it", func() bool { return !listed() && len(a.settings.LastTerminals) == 0 })

	// One that ended meanwhile is said to have, and none opens in its place.
	a.disconnectRemote()
	a.settings.LastTerminals = map[string][]SavedTerminal{a.sidebarComputers()[0].id: {{ID: "gone", Name: "旧终端"}}}
	until("a stale terminal", func() bool { return tt.HasText("旧终端") })
	click("旧终端")
	until("saying it ended", func() bool {
		return a.conn != nil && tt.HasText("终端「旧终端」已结束，请新建终端会话。") && !a.phoneTermOpen()
	})
	a.errorBanner = ""
	until("the strip gone", func() bool { return !tt.HasText("已结束，请新建") })

	until("工作台 shows apps and connected state", func() bool { return tt.HasText("添加应用") && tt.HasText("已连接") })
	snap(t, tt, "phone_windows.png")

	click("设置")
	a.localHost = mine // after the click: its banners move the page
	until("设置", func() bool { return tt.HasText("手机和当前连接") && tt.HasText("控制别的电脑") })
	snap(t, tt, "phone_settings.png")
	tt.Scroll(210, 600, 0, 240) // move the control row clear of the bottom tab bar
	click("声音和服务器")
	until("声音和服务器", func() bool { return tt.HasText("画质") && tt.HasText("播放电脑的声音") })
	click("返回")
	a.prefsSub = "creds" // its row is below the fold
	until("凭证", func() bool { return tt.HasText("密钥和密码") })
	click("返回")
	click("手机和当前连接")
	until("phones", func() bool { return tt.HasText("iPhone") && tt.HasText("移除…") })
	snap(t, tt, "phone_phones.png")
	click("移除…")
	until("asks before removing", func() bool { return tt.HasText("移除“iPhone”？") })
	snap(t, tt, "phone_remove_ask.png")
	click("移除")
	until("the phone is gone", func() bool { return len(mine.TrustedPeers()) == 0 && !tt.HasText("iPhone") })
}
