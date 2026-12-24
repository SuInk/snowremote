package uiapp

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/clientconn"
	"anyremote/internal/host"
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
		return tt.HasText("正在搜索附近的电脑…") && tt.HasText("窗口") && tt.HasText("终端") && !tt.HasText("变更")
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
	if !pump(t, tt, 2*time.Second, func() bool { return tt.HasText("我的") && tt.HasText("Tailscale") }) {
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

func TestDevicesPageOffersSignIn(t *testing.T) {
	a := newTestApp(t)
	a.page = navDevices
	tt := ui.NewTesterWith(a.View, 412, 868, ui.TesterOptions{})
	tt.SetScale(2)
	tt.SetInsets(50, 0, 28, 0)
	if !pump(t, tt, 2*time.Second, func() bool {
		return tt.HasText("登录") && tt.HasText("登录同一 AnyRemote 账号或同一 Tailscale 账号的电脑和手机会自动出现在这里，不用配对")
	}) {
		t.Fatalf("devices page has no Tailscale login card; texts: %v", tt.Texts())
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
		return tt.HasText("我的设备") && tt.HasText(thisComputerName()) && !tt.HasText("帮别人远程协助")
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
	srv := startHost(t, host.Config{FixedPIN: "246810"})
	a := newTestApp(t)
	a.simulateMobile = false
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	trustOn(t, a, ep, "246810")
	a.connectToEndpoint(ep)

	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	if !pump(t, tt, 6*time.Second, func() bool {
		return a.conn != nil && a.page == navWindows && tt.HasText("终端") &&
			(tt.HasText("AI 编程") || tt.HasText("其他窗口") || tt.HasText("电脑上还没有打开的窗口"))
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
	// 设置 opens on 通用 with whether this computer can be controlled and what people do change; the
	// sidebar lists two more pages. The rest is under 高级, and 公告 have no switch.
	if !pump(t, tt, 2*time.Second, func() bool {
		for _, w := range []string{"通用", "服务器", "网络", "保持唤醒", "共享剪贴板", "连接记录", "本机地址", "开机时打开", "语言", "高级", "反馈问题或建议"} {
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
	gone("通用", "有公告时通知", "播放电脑的声音", "有设备连上时通知", "合盖也保持唤醒", "关闭窗口后留在菜单栏", "局域网里的陌生设备可以请求连接",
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
	a.hasBattery = true
	stay, _ := closeStaysText()
	advanced := []string{"局域网里的陌生设备可以请求连接", stay}
	if runtime.GOOS == "darwin" {
		advanced = append(advanced, "合盖也保持唤醒")
	}
	click("高级", advanced...)
	snap(t, tt, "desktop_prefs_advanced.png")
	click("高级")

	// What opens from a page has a link back to it.
	click("连接记录", "有设备连上时通知", "还没有设备连过这台 Mac")
	snap(t, tt, "desktop_prefs_connlog.png")
	click("返回 通用", "保持唤醒")
	click("反馈问题或建议", "提交反馈")
	click("返回 通用", "保持唤醒")
	click("服务器", "添加服务器", "密钥和密码")
	snap(t, tt, "desktop_prefs_servers.png")
	click("管理…", "记住的密码")
	snap(t, tt, "desktop_prefs_creds.png")
	click("返回 服务器", "添加服务器")
	a.settings.TailnetOn = true
	click("网络", "Tailscale", "WireGuard", "控制服务器")
	snap(t, tt, "desktop_prefs_network.png")

	// The narrow layout's page names open the page each is part of here.
	for sub, want := range map[string]string{"host": "保持唤醒", "control": "添加服务器", "tailscale": "控制服务器", "wireguard": "WireGuard"} {
		a.prefsSub = sub
		if tt.Frame(); !tt.HasText(want) {
			t.Errorf("%s: no %q; texts: %v", sub, want, tt.Texts())
		}
	}

	// Searching finds a page by what is on it, and opens 高级 for what is folded there.
	a.prefsSub, a.deviceSearch = "", "测试版"
	tt.Frame()
	if !tt.HasText("局域网里的陌生设备可以请求连接") {
		t.Errorf("search leaves 高级 folded; texts: %v", tt.Texts())
	}
	gone("a search for 测试版", "服务器", "网络")
	a.deviceSearch = "剪贴板"
	tt.Frame()
	gone("a search for 剪贴板", "服务器", "网络", "局域网里的陌生设备可以请求连接")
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
