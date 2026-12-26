package uiapp

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/discovery"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// appComputer is a fakeComputer with apps to open: each opens a window, but those that are running.
type appComputer struct{ *fakeComputer }

func (f appComputer) InstalledApps() ([]platform.InstalledApp, error) {
	return []platform.InstalledApp{
		{BundleID: "com.apple.TextEdit", Name: "TextEdit", Path: "/System/Applications/TextEdit.app"},
		{BundleID: "com.apple.Notes", Name: "Notes", Path: "/System/Applications/Notes.app"},
		{BundleID: "com.apple.Preview", Name: "Preview", Path: "/System/Applications/Preview.app"},
	}, nil
}

func (f appComputer) OpenApp(a platform.InstalledApp) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.ContainsFunc(f.wins, func(w protocol.WindowInfo) bool { return w.BundleID == a.BundleID }) {
		f.wins = append(slices.Clone(f.wins), protocol.WindowInfo{WindowID: 77, PID: 7, AppName: a.Name, BundleID: a.BundleID, Title: "未命名"})
	}
	return nil
}

// CloseWindow closes any but 12, which asks whether to save.
func (f appComputer) CloseWindow(id uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id != 12 {
		f.wins = slices.DeleteFunc(slices.Clone(f.wins), func(w protocol.WindowInfo) bool { return w.WindowID == id })
	}
	return nil
}

func appHome(t *testing.T) (*App, *ui.Tester, discovery.DiscoveredHost) {
	t.Helper()
	srv, ep := startFakeHost(t, appComputer{newFakeComputer(color.RGBA{40, 90, 160, 255},
		protocol.WindowInfo{WindowID: 12, PID: 2, AppName: "Preview", BundleID: "com.apple.Preview", Title: "合同.pdf"},
		protocol.WindowInfo{WindowID: 13, PID: 3, AppName: "Notes", BundleID: "com.apple.Notes", Title: "清单"})})
	a, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.cleanup)
	tt := ui.NewTesterWith(a.View, 1300, 860, ui.TesterOptions{Dark: true})
	trustOn(t, a, ep, "886644")
	dh := discovery.DiscoveredHost{Host: protocol.HostInfo{HostID: srv.HostInfo().HostID, Hostname: "Studio", HasGUI: true}, Endpoint: ep, Source: "lan", LastSeen: time.Now().Add(time.Hour)}
	a.discovered = []discovery.DiscoveredHost{dh}
	a.page, a.deviceSel = navDevices, "pc:"+dh.Host.HostID
	a.permScreenOK, a.permAccessOK = true, true
	return a, tt, dh
}

func clickOn(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%v: %v", err, tt.Texts())
	}
	tt.Frame()
}

// 新建窗口 connects first, lists the computer's apps, and opens the window of the one chosen.
func TestNewWindow(t *testing.T) {
	a, tt, _ := appHome(t)
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("新建窗口") && tt.HasText("新建终端") }) {
		t.Fatalf("not offered: %v", tt.Texts())
	}
	clickOn(t, tt, "新建窗口")
	if !pump(t, tt, 8*time.Second, func() bool { return tt.HasText("TextEdit") && tt.HasText("Notes") }) {
		t.Fatalf("no list: %v", tt.Texts())
	}
	pump(t, tt, 400*time.Millisecond, func() bool { return false })
	saveSnap(t, tt, "home_new_window.png")
	a.newUI.query = "textedit"
	tt.Frame()
	if !tt.HasText("TextEdit") {
		t.Errorf("search hides TextEdit: %v", tt.Texts())
	}
	clickOn(t, tt, "TextEdit")
	if a.newUI.open {
		t.Error("the list stays")
	}
	if !pump(t, tt, 8*time.Second, func() bool { return a.activeWindow != nil }) || a.activeWindow.WindowID != 77 {
		t.Fatalf("its window doesn't open: %+v", a.activeWindow)
	}
	a.leaveStreamToBrowser()

	// One that only comes to the front: the window it has.
	a.startApp(protocol.InstalledApp{ID: a.snapshot.Apps[slices.IndexFunc(a.snapshot.Apps, func(e protocol.AppEntry) bool { return e.Name == "Preview" })].ID, Name: "Preview"})
	if !pump(t, tt, 9*time.Second, func() bool { return a.activeWindow != nil }) || a.activeWindow.WindowID != 12 {
		t.Fatalf("the window it has doesn't open: %+v", a.activeWindow)
	}
}

// 新建终端 connects first too, and opens a new one.
func TestNewTerminal(t *testing.T) {
	a, tt, _ := appHome(t)
	pump(t, tt, 3*time.Second, func() bool { return tt.HasText("新建终端") })
	clickOn(t, tt, "新建终端")
	if !pump(t, tt, 8*time.Second, func() bool { return a.page == navTerminals && a.activeTermID != "" }) {
		t.Fatalf("page %v, terminal %q, connecting %v, %+v, %q", a.page, a.activeTermID, a.connecting, a.snapshot.Sessions, a.errorBanner)
	}
	if n := len(a.snapshot.Sessions); n != 1 {
		t.Errorf("%d terminals", n)
	}
	a.killTerm(a.activeTermID)
}

// The computer's numbers come while its 主页 shows, and stop being asked for after.
func TestHomeStats(t *testing.T) {
	a, tt, dh := appHome(t)
	a.connectToEndpoint(dh.Endpoint)
	pump(t, tt, 8*time.Second, func() bool { return a.conn != nil })
	a.page = navDevices
	if !pump(t, tt, 8*time.Second, func() bool { return len(a.stats.cpu) >= 2 }) {
		t.Fatalf("no numbers: %+v", a.stats)
	}
	for _, s := range []string{"CPU", "内存", "硬盘", "网络", "剩 "} {
		if !tt.HasText(s) {
			t.Errorf("no %s in %v", s, tt.Texts())
		}
	}
	saveSnap(t, tt, "home_stats_real.png")
	id := a.snapshot.Host.HostID
	a.stats = homeStats{asking: true, drawn: time.Now()} // these are drawn as they would be
	for i := range statsKept {
		v := float64(18 + (i*37)%23 + (i%11)*2)
		a.onSystemStats(id, protocol.SystemStats{CPU: v, Cores: 12, MemUsed: 13_700 << 20, MemTotal: 16 << 30, DiskUsed: 209e9, DiskTotal: 245e9,
			NetDown: uint64((i*7919)%2400) << 10, NetUp: 84 << 10})
	}
	for _, sz := range [][2]int{{1120, 760}, {1440, 900}, {760, 700}} {
		tt.SetSize(sz[0], sz[1])
		tt.Advance(500 * time.Millisecond)
		saveSnap(t, tt, fmt.Sprintf("home_stats_%d.png", sz[0]))
	}
	a.page = navFiles
	a.stats.asking = false
	a.askSystemStats()
	a.stats.drawn = time.Now().Add(-time.Minute)
	if !pump(t, tt, 3*statsEvery, func() bool { return !a.stats.asking }) {
		t.Error("still asking while nothing shows it")
	}

	for n, want := range map[float64]string{0: "0 B", 900: "900 B", 80 << 10: "80 KB", 1.25 * (1 << 20): "1.2 MB", 16 << 30: "16 GB", 13_700 << 20: "13.4 GB"} {
		if got := byteText(n, 1024); got != want {
			t.Errorf("%v: %q, want %q", n, got, want)
		}
	}
}

// A window closed from here goes; one whose app asks first stays, and that is said.
func TestCloseWindow(t *testing.T) {
	a, tt, dh := appHome(t)
	a.connectToEndpoint(dh.Endpoint)
	if !pump(t, tt, 8*time.Second, func() bool { return a.conn != nil && a.snapshot.Host.CloseWindow }) {
		t.Fatal("the computer doesn't say it closes windows")
	}
	a.page = navWindows
	tt.Frame()
	if err := tt.RightClick("合同.pdf"); err != nil {
		t.Fatalf("%v: %v", err, tt.Texts())
	}
	if err := tt.ChooseMenuItem("关闭窗口"); err != nil {
		t.Fatalf("%v; menu: %v", err, tt.Menu())
	}
	if !pump(t, tt, 6*time.Second, func() bool { return strings.Contains(a.errorBanner, "窗口还没关") }) {
		t.Errorf("says %q of a window that stays", a.errorBanner)
	}
	has := func(id uint32) bool {
		return slices.ContainsFunc(a.snapshot.Apps, func(e protocol.AppEntry) bool {
			return slices.ContainsFunc(e.Windows, func(w protocol.WindowInfo) bool { return w.WindowID == id })
		})
	}
	a.errorBanner = ""
	_ = a.conn.CloseWindow(13)
	if !pump(t, tt, 6*time.Second, func() bool { return !has(13) }) || !has(12) || a.errorBanner != "" {
		t.Errorf("after closing 13: %+v, %q", a.snapshot.Apps, a.errorBanner)
	}
}
