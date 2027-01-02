package uiapp

import (
	"context"
	"fmt"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

func pump(t *testing.T, tt *ui.Tester, timeout time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tt.Advance(25 * time.Millisecond)
		tt.Frame()
		if cond() {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return false
}

// snap saves a screenshot when ANYREMOTE_MOBILE_SNAP_DIR is set.
func snap(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("ANYREMOTE_MOBILE_SNAP_DIR")
	if dir == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func newTestApp(t *testing.T) *App {
	t.Helper()
	a, err := New(Options{SimulateMobile: true, ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.cleanup)
	a.settings = defaultUserSettings()
	return a
}

func startHost(t *testing.T, cfg host.Config) *host.Server {
	t.Helper()
	cfg.ListenAddr = "127.0.0.1:0"
	cfg.ConfigDir = t.TempDir()
	srv, err := host.NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); _ = srv.Shutdown() })
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	return srv
}

func TestDevicesPageHasNoAddressOrCode(t *testing.T) {
	a := newTestApp(t)
	a.page = navDevices
	tt := ui.NewTesterWith(a.View, 412, 868, ui.TesterOptions{})
	tt.SetScale(2)
	tt.SetInsets(50, 0, 28, 0)
	if !pump(t, tt, 2*time.Second, func() bool {
		return tt.HasText("正在搜索附近的电脑…") && tt.HasText("工作台") && tt.HasText("设置") && !tt.HasText("变更")
	}) {
		t.Fatalf("devices page; texts: %v", tt.Texts())
	}
	for _, gone := range []string{"添加电脑", "扫码连接", "输入地址", "配对码"} {
		if tt.HasText(gone) {
			t.Errorf("devices page still offers %q", gone)
		}
	}
	snap(t, tt, "devices.png")
}

// Tailscale is set in settings, and its sign-in heads the 电脑 page while the node is not on the tailnet.
func TestSettingsHoldTailscale(t *testing.T) {
	a := newTestApp(t)
	a.page = navPreferences
	tt := ui.NewTesterWith(a.View, 412, 868, ui.TesterOptions{})
	tt.SetScale(2)
	tt.SetInsets(50, 0, 28, 0)
	if !pump(t, tt, 2*time.Second, func() bool { return tt.HasText("设置") && tt.HasText("Tailscale") }) {
		t.Fatalf("settings page; texts: %v", tt.Texts())
	}
	snap(t, tt, "prefs.png")
	if err := tt.Click("Tailscale"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 2*time.Second, func() bool { return tt.HasText("内置 Tailscale") }) {
		t.Fatalf("settings page; texts: %v", tt.Texts())
	}
	for _, gone := range []string{"Connect 网关", "网关"} {
		if tt.HasText(gone) {
			t.Errorf("settings still offer %q", gone)
		}
	}
	snap(t, tt, "prefs_tailscale.png")
}

func TestDevicesPageOffersSignInWithoutCodes(t *testing.T) {
	a := newTestApp(t)
	a.page = navDevices
	tt := ui.NewTesterWith(a.View, 412, 868, ui.TesterOptions{})
	tt.SetScale(2)
	tt.SetInsets(50, 0, 28, 0)
	if !pump(t, tt, 2*time.Second, func() bool {
		return !tt.HasText("关联设备") && !tt.HasText("匹配码") && tt.HasText("登录 SnowRemote") && !a.signInOpen
	}) {
		t.Fatalf("unexpected device prompts; texts: %v", tt.Texts())
	}
}

// TailnetOn is on for a new install, and off stays off.
func TestTailnetOnByDefault(t *testing.T) {
	dir := t.TempDir()
	if !loadUserSettings(dir).TailnetOn {
		t.Fatal("a new install should have the built-in Tailscale on")
	}
	cfg := loadUserSettings(dir)
	cfg.TailnetOn = false
	saveUserSettings(dir, cfg)
	if loadUserSettings(dir).TailnetOn {
		t.Fatal("turning the built-in Tailscale off did not stick")
	}
}

// Tests must never write the user's real ui_settings.json.
func TestSettingsStayInConfigDir(t *testing.T) {
	a := newTestApp(t)
	a.settings.TailnetControlURL = "https://test.invalid"
	a.saveSettings()
	if _, err := os.Stat(filepath.Join(a.configDir, "ui_settings.json")); err != nil {
		t.Fatalf("settings not saved in the app's config dir: %v", err)
	}
	if loadUserSettings(a.configDir).TailnetControlURL != "https://test.invalid" {
		t.Fatal("settings did not round-trip through the config dir")
	}
}

func TestDesktopLayout(t *testing.T) {
	srv := startHost(t, host.Config{})
	a := newTestApp(t)
	a.simulateMobile = false // a Mac window
	a.localHost = srv
	a.localHostOn = true
	a.page = navDevices

	// The device list with this Mac chosen: no switch to share it, and no way to someone else's computer.
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	if !pump(t, tt, 3*time.Second, func() bool {
		return tt.HasText("设备互联") && tt.HasText("添加电脑") && !tt.HasText("帮别人远程协助")
	}) {
		t.Fatalf("desktop home; texts: %v", tt.Texts())
	}
	for _, gone := range []string{"共享这台 Mac", "允许手机连接", "服务器", "添加 SSH 服务器…"} {
		if tt.HasText(gone) {
			t.Fatalf("home still shows %q; texts: %v", gone, tt.Texts())
		}
	}
	if !a.desktop {
		t.Fatal("a 1120-wide Mac window should use the sidebar layout")
	}
	exact := func(want string) bool {
		for _, s := range tt.Texts() {
			if s == want {
				return true
			}
		}
		return false
	}
	// The footer shows a standalone status. macOS permission checks can take precedence.
	if !exact("仅局域网") && !exact("需授权") && !exact("可被连接") {
		t.Fatalf("missing standalone desktop status: %v", tt.Texts())
	}
	if exact("设备") {
		t.Fatal("the phone tab bar is shown on desktop")
	}
	snap(t, tt, "desktop_home.png")

	// The + atop the sidebar opens 添加电脑: nearby computers, and no address to type.
	if err := tt.Click("添加电脑"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 2*time.Second, func() bool {
		return a.addOpen && tt.HasText("正在找附近的电脑…") && !tt.HasText("不在列表里？输入它的地址")
	}) {
		t.Fatalf("sidebar did not open 添加电脑; texts: %v", tt.Texts())
	}
	snap(t, tt, "desktop_devices.png")

	// Narrowed to a phone's width it is the phone layout again.
	tt.SetSize(420, 868)
	if !pump(t, tt, 2*time.Second, func() bool { return !a.desktop && tt.HasText("电脑") }) {
		t.Fatalf("narrow window kept the desktop layout; texts: %v", tt.Texts())
	}
}

// The desktop app is a remote control: the sidebar lists the computer's open windows and terminals,
// and there is no conversation UI.
func TestDesktopSidebarListsWindows(t *testing.T) {
	// A headless runner has no real desktop windows.
	desktop := newFakeComputer(color.RGBA{40, 90, 160, 255}, protocol.WindowInfo{
		WindowID: 701, PID: 9001, AppName: "Antigravity", BundleID: "com.google.antigravity",
		Title: "sidebar.go", Bounds: protocol.Rect{Width: 1200, Height: 800}, Focused: true,
	})
	srv := startHost(t, host.Config{FixedPIN: "246810", Platform: desktop})
	a := newTestApp(t)
	a.simulateMobile = false
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	trustOn(t, a, ep, "246810")
	a.connectToEndpoint(ep)

	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	if !pump(t, tt, 6*time.Second, func() bool {
		return a.conn != nil && a.page == navWindows && tt.HasText("终端") &&
			hasPart(tt, "sidebar.go")
	}) {
		t.Fatalf("desktop windows sidebar; banner %q; texts: %v", a.errorBanner, tt.Texts())
	}
	for _, gone := range []string{"新对话", "要让电脑做什么？", "对话"} {
		if tt.HasText(gone) {
			t.Fatalf("remote control app still shows %q; texts: %v", gone, tt.Texts())
		}
	}
	snap(t, tt, "desktop_windows.png")
}

func TestPreferencesAreFew(t *testing.T) {
	srv := startHost(t, host.Config{})
	a := newTestApp(t)
	a.simulateMobile = false
	a.localHost = srv
	a.localHostOn = true
	a.page = navPreferences
	tt := ui.NewTesterWith(a.View, 1120, 1100, ui.TesterOptions{})
	tt.SetScale(2)
	// Settings opens on the first sidebar page. Navigate to General before checking its controls.
	if !pump(t, tt, 2*time.Second, func() bool { return tt.HasText("登录 Tailscale") && tt.HasText("MCP") }) {
		t.Fatalf("account preferences: %v", tt.Texts())
	}
	if err := tt.Click("通用"); err != nil {
		t.Fatal(err)
	}
	stay, _ := closeStaysText()
	if !pump(t, tt, 2*time.Second, func() bool {
		for _, w := range []string{"设备互联", "通用", "保持唤醒", "开机时打开", "语言", "关于", stay, "退出 SnowRemote"} {
			if !tt.HasText(w) {
				return false
			}
		}
		return true
	}) {
		t.Fatalf("preferences; texts: %v", tt.Texts())
	}
	gone := func(where string, texts ...string) {
		t.Helper()
		for _, g := range texts {
			if tt.HasText(g) {
				t.Errorf("%q is on %s; texts: %v", g, where, tt.Texts())
			}
		}
	}
	gone("通用", "连接记录", "本机地址", "局域网里的陌生设备可以请求连接", "服务器", "网络设置", "高级", "反馈问题或建议", "检查更新…", "有公告时通知", "播放电脑的声音", "有设备连接时通知", "合盖也保持唤醒",
		"Tailscale 账号", "WireGuard", "画质", "网关", "Connect 网关", "滚轮速度倍率", "恢复出厂默认偏好设置", srv.PIN())
	if n := strings.Count(strings.Join(tt.Texts(), "\n"), "去授权…"); n > 0 {
		t.Errorf("the permission banner doubles the status card; texts: %v", tt.Texts())
	}
	snap(t, tt, "desktop_prefs.png")
	click := func(label string, want ...string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if !pump(t, tt, time.Second, func() bool {
			for _, w := range want {
				if !tt.HasText(w) {
					return false
				}
			}
			return true
		}) {
			t.Fatalf("%s did not open; texts: %v", label, tt.Texts())
		}
	}
	// 设备互联 merges device group, Tailscale, WireGuard, LAN incoming permissions, and connection history.
	click("设备互联", "本机地址", "连接记录", tr("还没有设备连过这台 Mac"))
	gone("设备互联", "有设备连接时通知", "局域网陌生设备可请求连接", "共享剪贴板", "自动端口映射（UPnP / NAT-PMP）")
	flip := func(label string) {
		t.Helper()
		sw, ok := tt.AccessByRole(ui.RoleSwitch, label)
		if !ok {
			t.Fatalf("no switch for %q", label)
		}
		r := sw.Bounds
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	}
	click("通知设置", "有设备连接时通知", "收到消息时通知", "收到文件时通知", "有新公告时通知", "收到反馈回复时通知")
	snap(t, tt, "desktop_prefs_notifications.png")
	for i, label := range []string{"有设备连接时通知", "收到消息时通知", "收到文件时通知", "有新公告时通知", "收到反馈回复时通知"} {
		flip(label)
		if a.settings.ConnectNotifyOff != (i == 0) || a.settings.MessageNotifyOff != (i == 1) || a.settings.FileNotifyOff != (i == 2) || a.settings.AnnouncementNotifyOff != (i == 3) || a.settings.ReplyNotifyOff != (i == 4) {
			t.Fatalf("wrong notification changed for %s", label)
		}
		flip(label)
		if a.settings.ConnectNotifyOff || a.settings.MessageNotifyOff || a.settings.FileNotifyOff || a.settings.AnnouncementNotifyOff || a.settings.ReplyNotifyOff {
			t.Fatalf("notification not restored for %s", label)
		}
	}
	a.settings.ClipboardShareOff, a.settings.PortMappingOff = true, true // by an earlier version: it can be undone
	click("设备互联", "共享剪贴板", "自动端口映射（UPnP / NAT-PMP）")
	flip("共享剪贴板")
	flip("自动端口映射（UPnP / NAT-PMP）")
	if a.settings.ClipboardShareOff || a.settings.PortMappingOff {
		t.Error("what an earlier version turned off can't be turned on again")
	}
	click("设备互联", "连接记录")
	snap(t, tt, "desktop_prefs_connections.png")
	click("关于", "反馈问题或建议")
	snap(t, tt, "desktop_prefs_about.png")
	click("反馈问题或建议", "提交反馈")
	click("返回 关于", "反馈问题或建议")
	a.settings.TailnetOn = true
	if tt.HasText("SnowRemote " + shownVersion()) {
		t.Error("the version is at the foot of 设置's sidebar; it is in 关于")
	}
	click("设备互联", "登录 Tailscale", "使用自建服务器", "其他网络", "WireGuard")
	click("WireGuard", "返回 设备互联", "通过自建 WireGuard 网络连接")
	snap(t, tt, "desktop_prefs_wireguard.png")
	click("返回 设备互联", "其他网络")

	// The narrow layout's page names open the page each is part of here.
	for sub, want := range map[string]string{"host": "保持唤醒", "control": "保持唤醒", "tailscale": "登录 Tailscale", "wireguard": "WireGuard", "connlog": "连接记录"} {
		a.prefsSub = sub
		if tt.Frame(); !tt.HasText(want) {
			t.Errorf("%s: no %q; texts: %v", sub, want, tt.Texts())
		}
	}

	// Searching finds a page by what is on it.
	a.prefsSub, a.deviceSearch = "general", "测试版"
	tt.Frame()
	gone("a search for 测试版", "设备互联")
	if !tt.HasText("关于") {
		t.Error("测试版 should find 关于")
	}
	a.deviceSearch = "剪贴板"
	tt.Frame()
	gone("a search for 剪贴板", "MCP", "关于")
	if !tt.HasText("设备互联") {
		t.Error("剪贴板 should find 设备互联")
	}
	a.deviceSearch = "headscale"
	tt.Frame()
	gone("a search for headscale", "关于", "没有符合的设置")
	if !tt.HasText("设备互联") {
		t.Error("headscale should find 设备互联")
	}
}

func TestProxyIP(t *testing.T) {
	for ip, want := range map[string]bool{"198.18.0.1": true, "198.19.255.1": true, "198.20.0.1": false, "192.168.1.8": false, "100.64.0.8": false, "fd00::1": false, "": false} {
		if proxyIP(ip) != want {
			t.Errorf("proxyIP(%q) = %v", ip, !want)
		}
	}
}

// trustOn has a test host trust the app's device, as if it were on the host's Tailscale account: the
// app itself connects only to computers that already trust it, and never sends a pairing code.
func trustOn(t *testing.T, a *App, endpoint, code string) {
	t.Helper()
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: endpoint, PIN: code, Store: a.authStore, ForceTCP: true})
	if err != nil {
		t.Fatalf("trust %s: %v", endpoint, err)
	}
	_ = cli.Close()
}
