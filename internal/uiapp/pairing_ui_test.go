package uiapp

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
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
	// 设置 opens on 通用, and the sidebar lists the rest in groups, each page about one thing; no
	// pairing code or gateway.
	if !pump(t, tt, 2*time.Second, func() bool {
		return tt.HasText("开机时打开") && tt.HasText("语言") && tt.HasText("更新") && tt.HasText("控制别的电脑") &&
			tt.HasText("有公告时通知") && tt.HasText("网络") && tt.HasText("WireGuard") && tt.HasText("连接记录")
	}) {
		t.Fatalf("preferences; texts: %v", tt.Texts())
	}
	for _, gone := range []string{"高级", "内置 Tailscale", "内置 WireGuard", "画质", "保持唤醒", "粘贴时同步剪贴板", "网关", "Connect 网关", "允许同账号设备控制这台 Mac", "滚轮速度倍率", "恢复出厂默认偏好设置", "允许他人用配对码协助", srv.PIN()} {
		if tt.HasText(gone) {
			t.Errorf("%q is still on the settings page", gone)
		}
	}
	// Grouped by who controls whom: who connected is with being controlled, keys with controlling.
	order := []string{"通用", "反馈", prefsGroups()[1].title, "权限和共享", "连接记录", "控制别的电脑", "声音和服务器", "凭证", "网络", "Tailscale", "WireGuard"}
	texts, at := tt.Texts(), -1
	for _, want := range order {
		i := slices.Index(texts[at+1:], want)
		if i < 0 {
			t.Fatalf("%q is not listed after the ones before it; texts: %v", want, texts)
		}
		at += 1 + i
	}
	snap(t, tt, "desktop_prefs.png")
	for _, p := range []struct {
		row, file string
		want      []string
	}{
		{"权限和共享", "desktop_prefs_host.png", []string{"保持唤醒", "共享剪贴板", "允许局域网设备请求连接", "本机地址"}},
		{"声音和服务器", "desktop_prefs_control.png", []string{"播放电脑的声音", "添加服务器"}},
		{"Tailscale", "desktop_prefs_tailscale.png", []string{"内置 Tailscale"}},
		{"WireGuard", "desktop_prefs_wireguard.png", []string{"内置 WireGuard"}},
		{"凭证", "desktop_prefs_creds.png", []string{"密钥和密码"}},
	} {
		if err := tt.Click(p.row); err != nil {
			t.Fatal(err)
		}
		if !pump(t, tt, time.Second, func() bool {
			for _, w := range p.want {
				if !tt.HasText(w) {
					return false
				}
			}
			return true
		}) {
			t.Fatalf("%s did not open; texts: %v", p.row, tt.Texts())
		}
		if n := strings.Count(strings.Join(tt.Texts(), "\n"), "去授权…"); p.want[0] == "保持唤醒" && n > 0 {
			t.Errorf("the permission banner doubles the status card; texts: %v", tt.Texts())
		}
		snap(t, tt, p.file)
	}
	// Searching finds a page by what is on it.
	a.deviceSearch = "剪贴板"
	tt.Frame()
	if !tt.HasText("权限和共享") || tt.HasText("连接记录") || tt.HasText("网络") {
		t.Errorf("search; texts: %v", tt.Texts())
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
