package uiapp

import (
	"fmt"
	"image/color"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/discovery"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// pairAs pairs a device named name with srv, as a phone does with a code.
func pairAs(t *testing.T, srv *host.Server, ep, name string) {
	t.Helper()
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	store.SetDeviceName(name)
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, PIN: "246810", Store: store, ForceTCP: true, Platform: "ios"})
	if err != nil {
		t.Fatal(err)
	}
	_ = cli.Close()
}

func macApp(t *testing.T) (*App, *host.Server, *ui.Tester) {
	return desktopAppWithPlatform(t, nil)
}

func desktopAppWithPlatform(t *testing.T, plat platform.Provider) (*App, *host.Server, *ui.Tester) {
	t.Helper()
	srv := startHost(t, host.Config{FixedPIN: "246810", Platform: plat})
	a := newTestApp(t)
	a.simulateMobile = false
	a.localHost, a.localHostOn, a.page = srv, true, navDevices
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	return a, srv, tt
}

// The page of a computer being connected to only says so; the computer's right click stops it.
func TestConnectingPageHasNoCancel(t *testing.T) {
	a, _, tt := macApp(t)
	a.localHost = nil // the computer is on 127.0.0.1 here, which the app refuses while it has its own host
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	found := []discovery.DiscoveredHost{{Endpoint: silent.Addr().String(), Source: "lan",
		Host: protocol.HostInfo{HostID: "0123456789abcdef", Hostname: "miku.local", HasGUI: true, OS: "darwin"}}}
	until := func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, tt, 3*time.Second, func() bool { a.discovered = found; return ok() }) {
			t.Fatalf("%s; page %d; texts: %v", what, a.page, tt.Texts())
		}
	}
	until("the computer", func() bool { return tt.HasText("miku.local") })
	if err := tt.RightClick("miku.local"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("打开终端"); err != nil {
		t.Fatalf("%v; menu: %v", err, tt.Menu())
	}
	until("the connecting page", func() bool { return a.connecting && tt.HasText("第一次连接可能要几秒") })
	saveSnap(t, tt, "connecting.png")
	if tt.HasText("取消") {
		t.Fatal("the page has a 取消 while connecting")
	}
	if err := tt.RightClick("miku.local"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("断开连接"); err != nil {
		t.Fatalf("%v; menu: %v", err, tt.Menu())
	}
	until("stopped, back at the devices", func() bool { return !a.connecting && a.conn == nil && a.page == navDevices })
}

// A paired phone is removed from its row's right click or its page; the older pairing of the same
// phone goes with it, and other phones stay.
func TestRemovePairedPhone(t *testing.T) {
	a, srv, tt := macApp(t)
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	pairAs(t, srv, ep, "iPhone")
	pairAs(t, srv, ep, "iPhone") // different phone, same display name
	pairAs(t, srv, ep, "Pixel")
	a.deviceSel = "all"
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("iPhone") && tt.HasText("Pixel") }) {
		t.Fatalf("phones not listed: %v", tt.Texts())
	}

	if err := tt.RightClick("Pixel"); err != nil {
		t.Fatal(err)
	}
	if m := tt.Menu(); !slices.Contains(m, "移除设备…") {
		t.Fatalf("a phone's menu: %v", m)
	}
	if err := tt.ChooseMenuItem("移除设备…"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, time.Second, func() bool { return tt.HasText("移除“Pixel”？") }) {
		t.Fatalf("no question: %v", tt.Texts())
	}
	snap(t, tt, "remove_ask.png")
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, 400*time.Millisecond, func() bool { return false })
	if n := len(srv.TrustedPeers()); n != 3 {
		t.Fatalf("取消 removed something: %d peers", n)
	}

	if err := tt.Click("iPhone"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, 200*time.Millisecond, func() bool { return false })
	snap(t, tt, "remove_page.png")
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, 200*time.Millisecond, func() bool { return false })
	if err := tt.Click("移除设备…"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, 300*time.Millisecond, func() bool { return false })
	if err := tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, time.Second, func() bool { return len(srv.TrustedPeers()) == 2 && tt.HasText("iPhone") }) {
		t.Fatalf("removing a phone should leave its namesake alone: %v", tt.Texts())
	}
	peers := srv.TrustedPeers()
	for _, name := range []string{"iPhone", "Pixel"} {
		if peers[0].DeviceName != name && peers[1].DeviceName != name {
			t.Fatalf("missing %s: %+v", name, peers)
		}
	}
	if !a.showingAllDevices() {
		t.Fatalf("still on the removed device: %q", a.deviceSel)
	}
}

// screenComputer is a fakeComputer with a screen.
type screenComputer struct{ *fakeComputer }

func (screenComputer) ListDisplays() ([]protocol.DisplayInfo, error) {
	return []protocol.DisplayInfo{{DisplayID: 1, Bounds: protocol.Rect{Width: 1600, Height: 1000}}}, nil
}

// Every row of 全部设备 has a right click with what can be done with it, connected or not.
func TestDeviceMenus(t *testing.T) {
	a, srv, tt := macApp(t)
	pairAs(t, srv, fmt.Sprintf("127.0.0.1:%d", srv.Port()), "Pixel")
	far, ep := startFakeHost(t, screenComputer{newFakeComputer(color.RGBA{40, 90, 160, 255})})
	h := protocol.HostInfo{HostID: far.HostInfo().HostID, Hostname: "Studio", HasGUI: true}
	menu := func(row string, want, not []string) {
		t.Helper()
		if !pump(t, tt, 5*time.Second, func() bool {
			a.discovered = []discovery.DiscoveredHost{{Host: h, Endpoint: ep, Source: "tailscale", LastSeen: time.Now().Add(time.Hour)}}
			a.page, a.deviceSel = navDevices, "all"
			return tt.HasText(row)
		}) {
			t.Fatalf("%s not listed: %v", row, tt.Texts())
		}
		if err := tt.RightClick(row); err != nil {
			t.Fatal(err)
		}
		got := tt.Menu()
		t.Logf("%s: %v", row, got)
		for _, w := range want {
			if !slices.Contains(got, w) {
				t.Errorf("%s has no %s: %v", row, w, got)
			}
		}
		for _, n := range not {
			if slices.Contains(got, n) {
				t.Errorf("%s has %s: %v", row, n, got)
			}
		}
	}
	far1 := []string{"进入桌面", "仅观看", "打开终端", "会话", "浏览电脑文件", "端口转发", "复制名称", "复制地址", "移到分组"}
	menu("Pixel", []string{"会话", "复制名称", "移除设备…"}, []string{"断开连接", "移到分组"})
	menu(hostDisplayName(), []string{"共享与权限", "复制名称"}, []string{"移除设备…", "移到分组"})
	menu("Studio", append(far1, "连接"), []string{"断开连接", "发送文件"})

	// 会话 on a computer not connected to connects, and lands there.
	trustOn(t, a, ep, "886644")
	a.localHost, a.localHostOn = nil, false // Studio is on this machine too, which it wouldn't connect to
	if err := tt.ChooseMenuItem("会话"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 5*time.Second, func() bool { return a.conn != nil && len(a.snapshot.Displays) > 0 }) || a.page != navChat {
		t.Fatalf("会话 led to page %v, connected %v: %q %q connecting %v, wants %q", a.page, a.conn != nil, a.failedMsg, a.errorBanner, a.connecting, a.desiredEndpoint)
	}

	// The computer's own page has the same tabs at its top, level with its name, or right under it in
	// a narrow window; each leads to its page.
	for _, w := range []int{1280, 760} {
		tt.SetSize(w, 800)
		for label, pg := range map[string]navPage{"窗口": navWindows, "终端": navTerminals, "文件": navFiles, "端口转发": navPorts} {
			a.page = navDevices
			for _, sc := range a.sidebarComputers() {
				a.deviceSel = pcKey(sc)
			}
			tt.Frame()
			tt.Advance(400 * time.Millisecond)
			saveSnap(t, tt, fmt.Sprintf("dev_tabs_%d.png", w))
			at, ok := tt.Find(label)
			if !ok || at.Y > 120 {
				t.Fatalf("%s at %v (%v) in a window %d wide: %v", label, at, ok, w, tt.Texts())
			}
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.page != pg {
				t.Fatalf("%s led to page %v, not %v", label, a.page, pg)
			}
		}
	}
	tt.SetSize(1280, 820)
	menu("Studio", append(far1, "断开连接", "发送文件", "发送剪贴板"), []string{"连接"})
	if err := tt.ChooseMenuItem("断开连接"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 2*time.Second, func() bool { return a.conn == nil }) {
		t.Fatal("still connected")
	}
}

// The gap beside the sidebar resizes it, within limits, hides it past them, and keeps the width.
func TestSidebarDrag(t *testing.T) {
	a, _, tt := macApp(t)
	tt.Frame()
	tt.Frame()
	width := func() float32 { return a.sideWidth(1120) }
	drag := func(from float32, to ...float32) {
		tt.Move(from, 400)
		tt.Frame()
		tt.Press(from, 400)
		tt.Frame()
		for _, x := range to {
			tt.Move(x, 400)
			tt.Frame()
		}
	}
	drop := func(x float32) { tt.Release(x, 400); tt.Frame(); tt.Frame() }

	tt.Move(252, 400)
	tt.Frame()
	if tt.Cursor() != ui.CursorResizeEW {
		t.Fatalf("no resize cursor over the edge: %v", tt.Cursor())
	}
	pump(t, tt, 200*time.Millisecond, func() bool { return false })
	snap(t, tt, "side_hover.png")

	drag(252, 280, 322)
	pump(t, tt, 200*time.Millisecond, func() bool { return false })
	snap(t, tt, "side_dragging.png")
	drop(322)
	if width() != 326 || loadUserSettings(a.configDir).SidebarWidth != 326 {
		t.Fatalf("dragged to %v, saved %v; want 326", width(), loadUserSettings(a.configDir).SidebarWidth)
	}

	drag(322, 700)
	drop(700)
	if width() != sidebarMax {
		t.Fatalf("widest %v", width())
	}
	// Past the narrowest it stops, then hides; the same drag brings it back.
	drag(396, 160)
	if width() != sidebarMin || a.sideHidden {
		t.Fatalf("narrowest %v, hidden %v", width(), a.sideHidden)
	}
	snap(t, tt, "side_narrow.png")
	tt.Move(60, 400)
	tt.Frame()
	if !a.sideHidden {
		t.Fatal("dragged to the window's edge, the sidebar still shows")
	}
	tt.Move(300, 400)
	tt.Frame()
	if a.sideHidden || width() != 304 {
		t.Fatalf("dragged back: hidden %v, width %v", a.sideHidden, width())
	}
	tt.Move(40, 400)
	tt.Frame()
	drop(40)
	if !a.sideHidden || width() != sidebarMax {
		t.Fatalf("tucked away: hidden %v, width to come back to %v", a.sideHidden, width())
	}
	a.sideHidden = false
	tt.Frame()
	tt.Frame()
	tt.ClickAt(396, 400)
	tt.ClickAt(396, 400)
	tt.Frame()
	if width() != sidebarWidth {
		t.Fatalf("a double click left it at %v", width())
	}
}

// noScreen is a fakeComputer without a screen, as a server is.
type noScreen struct{ *fakeComputer }

func (noScreen) Permissions() platform.PermissionStatus { return platform.PermissionStatus{} }

// The + atop the sidebar adds a computer; connected to one, it also has a new terminal there and the
// windows to keep under 进行中. A computer without a screen has no windows to add.
func TestSidebarAddMenu(t *testing.T) {
	connect := func(t *testing.T, computer platform.Provider, ready func(a *App) bool) (*App, *ui.Tester) {
		a, _, tt := macApp(t)
		a.localHost, a.localHostOn = nil, false // the computer is on this machine too, which it wouldn't connect to
		_, ep := startFakeHost(t, computer)
		trustOn(t, a, ep, "886644")
		a.connectToEndpoint(ep)
		if !pump(t, tt, 5*time.Second, func() bool { return a.conn != nil && a.snapshot.Host.HostID != "" && ready(a) }) {
			t.Fatalf("not connected: %+v", a.snapshot)
		}
		return a, tt
	}
	click := func(t *testing.T, tt *ui.Tester, label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %v", err, tt.Texts())
		}
		tt.Advance(400 * time.Millisecond)
	}

	t.Run("windows", func(t *testing.T) {
		notes := protocol.WindowInfo{WindowID: 7, AppName: "Notes", Title: "Shopping"}
		a, tt := connect(t, newFakeComputer(color.RGBA{40, 90, 160, 255}, notes), func(a *App) bool {
			return slices.ContainsFunc(a.snapshot.Apps, func(app protocol.AppEntry) bool { return len(app.Windows) > 0 })
		})
		click(t, tt, "添加")
		saveSnap(t, tt, "side_add_menu.png")
		if !tt.HasText("新建终端") {
			t.Fatalf("no 新建终端 in the menu: %v", tt.Texts())
		}
		// A window chosen there is kept under 进行中.
		click(t, tt, "添加窗口")
		saveSnap(t, tt, "side_add_windows.png")
		click(t, tt, "Notes — Shopping")
		if len(a.settings.PinnedWindows) != 1 || !tt.HasText("进行中") {
			t.Fatalf("kept %v: %v", a.settings.PinnedWindows, tt.Texts())
		}
		saveSnap(t, tt, "side_add_kept.png")
		click(t, tt, "添加")
		click(t, tt, "添加电脑…")
		if !a.addOpen {
			t.Fatal("添加电脑 did not open")
		}
	})
	t.Run("no screen", func(t *testing.T) {
		a, tt := connect(t, noScreen{newFakeComputer(color.RGBA{40, 90, 160, 255})}, func(*App) bool { return true })
		click(t, tt, "添加")
		if tt.HasText("添加窗口") {
			t.Fatalf("windows to add without a screen: %v", tt.Texts())
		}
		click(t, tt, "新建终端")
		if a.page != navTerminals {
			t.Fatalf("新建终端 led to page %v", a.page)
		}
	})
}

// An incoming pairing alone gives us no address for a reverse connection.
func TestPairedDesktopWithoutDiscovery(t *testing.T) {
	a, srv, tt := macApp(t)
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	store.SetDeviceName("Desk-A")
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true, Platform: "darwin"})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	id := store.Identity().DeviceID
	a.deviceSel = "all"
	if !pump(t, tt, time.Second, func() bool { return tt.HasText("Desk-A") }) {
		t.Fatal("paired desktop disappeared from device overview")
	}
	if rows := a.offlineSidebarComputers(nil); len(rows) != 1 || rows[0].DeviceID != id || rows[0].Host || !rows[0].pairedDesktop {
		t.Fatalf("expected a paired desktop without host capability: %+v", rows)
	}
	if len(a.phonesWithPeers(nil)) != 0 {
		t.Fatal("desktop listed as a phone")
	}
	if len(a.sidebarComputers()) != 0 {
		t.Fatal("pairing alone must not create a host endpoint")
	}
	if err := tt.RightClick("Desk-A"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(tt.Menu(), "移除设备…") {
		t.Fatalf("no removal action: %v", tt.Menu())
	}
	a.discovered = []discovery.DiscoveredHost{{Endpoint: "192.0.2.1:24946", Source: "lan", Host: protocol.HostInfo{HostID: id, Hostname: "Desk-A", OS: "darwin"}}}
	if len(a.phonesWithPeers(nil)) != 0 || len(a.sidebarComputers()) != 1 || len(a.offlineSidebarComputers(a.sidebarComputers())) != 0 {
		t.Fatal("discovered desktop should only appear once")
	}
}
