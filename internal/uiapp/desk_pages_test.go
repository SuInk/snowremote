package uiapp

import (
	"bytes"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/devicegroup"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
	"anyremote/internal/terminalmcp"
)

// deskWithAway is the desktop app with one computer in the group, away, that was connected to before.
func deskWithAway(t *testing.T, dark bool) (*App, *ui.Tester) {
	t.Helper()
	a := newTestApp(t)
	a.simulateMobile = false
	self := a.authStore.Identity().DeviceID
	a.members = []devicegroup.Device{{ID: self, Name: "This Mac", Platform: "mac", Self: true}, {ID: "imac", Name: "客厅 iMac", Platform: "mac", Host: true}}
	a.records = newRecordStore(a.configDir)
	pic := newFakeComputer(color.RGBA{120, 90, 60, 255}).frame
	a.writeRecord("imac", recScreen, savedScreen{time.Now().Add(-2 * time.Hour), pic})
	a.writeRecord("imac", recConn, savedConn{Route: "局域网 · 3 ms", At: time.Now()})
	a.writeRecord("imac", recWindows, savedWindows{At: time.Now().Add(-2 * time.Hour), Windows: []savedWindow{
		{ID: 11, App: "照片", Title: "12 月", Still: pic}, {ID: 12, App: "Safari", Title: "菜谱"},
	}})
	a.writeRecord("imac", recTerms, map[string]savedTermText{"t1": {Text: "$ ls 照片\n一月 二月", Cwd: "/Users/me/照片", At: time.Now().Add(-2 * time.Hour)}})
	a.settings.LastTerminals = map[string][]SavedTerminal{"imac": {{"t2", "终端"}, {"t1", "整理照片"}}}
	a.deviceSel, a.page = "off:imac", navDevices
	tt := ui.NewTesterWith(a.View, 1200, 760, ui.TesterOptions{Dark: dark})
	tt.SetScale(2)
	for range 3 {
		tt.Frame()
	}
	return a, tt
}

// pointAtState rests the pointer on the line under the computer's name, in the bar.
func pointAtState(tt *ui.Tester) {
	tt.Move(295, 40)
	tt.Advance(2 * time.Second)
}

// A computer that is away still has its pages, with what was last seen, and messages wait for it.
func TestAwayComputerPages(t *testing.T) {
	a, tt := deskWithAway(t, true)
	want := func(page string, texts ...string) {
		t.Helper()
		for range 3 {
			tt.Frame()
		}
		snap(t, tt, "away_"+page+".png")
		for _, s := range texts {
			if !tt.HasText(s) {
				t.Errorf("%s: no %q in %v", page, s, tt.Texts())
			}
		}
	}
	tab := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	want("home", "客厅 iMac", "2 小时前的画面", "上次开着", "整理照片")
	pointAtState(tt)
	want("home_tip", "上次的路径：局域网 · 3 ms")
	tt.Move(600, 740)
	if tt.HasText("唤醒并进入桌面") {
		t.Error("offers to wake a computer it can't")
	}
	a.settings.WakeTargets = map[string][]protocol.WakeTarget{"imac": {{}}}
	want("home_wake", "唤醒并进入桌面", "唤醒")
	tab("窗口")
	want("windows", "照片", "菜谱", "点一个，会先唤醒电脑再打开它")
	tab("终端")
	want("terminals", "终端", "唤醒后接着用")
	a.awayTerm = "t1"
	want("terminal", "2 小时前的内容，只能看", "$ ls 照片\n一月 二月")
	tab("会话")
	want("chat", "发送")
	a.chatDraft = "先写着"
	tt.Frame()
	tab("发送")
	want("chat_queued", "先写着", "等它上线就发")
	if got := a.chatOf("imac"); len(got) != 1 || got[0].state != chatQueued {
		t.Fatalf("queued: %+v", got)
	}
	tab("不发了")
	if len(a.chatOf("imac")) != 0 {
		t.Error("still queued")
	}
	tab("文件")
	want("files", "它上线后才能看它的文件")
	tab("主页")
	want("home_again", "上次开着")
	a.clearRecords("imac")
	want("cleared", "客厅 iMac")
	if tt.HasText("2 小时前的画面") {
		t.Error("the picture is kept")
	}
}

// 全部设备: search in place, and the order chosen from 排序.
func TestAllDevicesSearchAndSort(t *testing.T) {
	a, tt := deskWithAway(t, true)
	a.members = append(a.members, devicegroup.Device{ID: "air", Name: "Air", Platform: "mac", Host: true})
	a.settings.LastUsed = map[string]int64{"imac": 20, "air": 10}
	a.deviceSel = "all"
	ids := func() (out []string) {
		for _, sec := range a.computerSections() {
			for _, d := range sec.rows {
				out = append(out, orderID(d))
			}
		}
		return
	}
	for mode, want := range map[string][]string{sortRecent: {"imac", "air"}, sortByName: {"air", "imac"}} {
		a.settings.DeviceSort = mode
		if got := ids(); !slices.Equal(got, want) {
			t.Errorf("%s: %v", mode, got)
		}
	}
	a.moveComputer("air", "imac", []string{"imac", "air"})
	if got := ids(); a.deviceSort() != sortByHand || !slices.Equal(got, []string{"air", "imac"}) {
		t.Errorf("by hand: %v %s", got, a.deviceSort())
	}
	tt.Frame()
	tt.Frame()
	snap(t, tt, "all_devices.png")
	listed := func(s string) bool { _, ok := tt.Access("更多 " + s); return ok }
	if !listed("Air") || !listed("客厅 iMac") {
		t.Fatalf("devices: %v", tt.Texts())
	}
	a.searchOpen = map[string]bool{"all-search": true}
	a.devicesQuery = "air"
	tt.Frame()
	tt.Frame()
	snap(t, tt, "all_devices_search.png")
	if !listed("Air") || listed("客厅 iMac") {
		t.Errorf("searched: %v", tt.Texts())
	}
}

func TestCrumbs(t *testing.T) {
	for _, tc := range []struct{ dir, home, want string }{
		{"/Users/me/Downloads/a", "/Users/me", "主目录=/Users/me Downloads=/Users/me/Downloads a=/Users/me/Downloads/a"},
		{"/Users/me2", "/Users/me", "/=/ Users=/Users me2=/Users/me2"},
		{`C:\Users\me\Docs`, `C:\Users\me`, `主目录=C:\Users\me Docs=C:\Users\me\Docs`},
		{`D:\x\y`, `C:\Users\me`, `D:=D:\ x=D:\x y=D:\x\y`},
	} {
		var got []string
		for _, cr := range crumbsOf(tc.dir, tc.home) {
			got = append(got, cr.name+"="+cr.path)
		}
		if s := strings.Join(got, " "); s != tc.want {
			t.Errorf("%s: %s", tc.dir, s)
		}
	}
}

// The connected computer's pages share one bar, whose tabs keep their places.
func TestComputerTabsStay(t *testing.T) {
	plat := newFakeComputer(color.RGBA{40, 90, 160, 255},
		protocol.WindowInfo{WindowID: 701, PID: 9001, AppName: "Claude", BundleID: "com.anthropic.claudefordesktop", Title: "修登录页", Bounds: protocol.Rect{Width: 1600, Height: 1000}},
		protocol.WindowInfo{WindowID: 702, PID: 9002, AppName: "Safari", BundleID: "com.apple.Safari", Title: "菜谱", Bounds: protocol.Rect{Width: 1600, Height: 1000}})
	_, ep := startFakeHost(t, plat)
	for _, dark := range []bool{true, false} {
		a := newTestApp(t)
		a.simulateMobile = false
		a.records = newRecordStore(a.configDir)
		a.downloadsDir = filepath.Join(a.configDir, "dl")
		trustOn(t, a, ep, "886644")
		tt := ui.NewTesterWith(a.View, 1200, 760, ui.TesterOptions{Dark: dark})
		tt.SetScale(2)
		tt.Frame()
		a.connectToEndpoint(ep)
		if !pump(t, tt, 8*time.Second, func() bool { return a.conn != nil && len(a.snapshot.Apps) > 0 }) {
			t.Fatalf("not connected: %v", tt.Texts())
		}
		a.discovered = []discovery.DiscoveredHost{{Host: protocol.HostInfo{HostID: a.snapshot.Host.HostID, Hostname: "Studio", HasGUI: true}, Endpoint: ep, Source: "lan"}}
		a.addChat(chatItem{kind: chatText, text: "写好的文字", state: chatDone})
		a.addChat(chatItem{kind: chatClip, text: "npm run dev", state: chatDone})
		at := map[string]float32{}
		for name, pg := range map[string]navPage{"windows": navWindows, "terminals": navTerminals, "chat": navChat, "files": navFiles, "ports": navPorts} {
			a.selectConnected()
			a.page = pg
			end := time.Now().Add(700 * time.Millisecond)
			pump(t, tt, time.Second, func() bool { return time.Now().After(end) })
			snap(t, tt, "page_"+name+map[bool]string{true: "", false: "_light"}[dark]+".png")
			for _, label := range []string{"主页", "端口转发"} {
				info, ok := tt.Access(label)
				if !ok {
					t.Fatalf("%s: no %s: %v", name, label, tt.Texts())
				}
				if x, seen := at[label]; seen && x != info.Bounds.X {
					t.Errorf("%s: %s at %v, was at %v", name, label, info.Bounds.X, x)
				}
				at[label] = info.Bounds.X
			}
			for _, text := range tt.Texts() {
				if strings.Contains(text, "互传文字") && name != "chat" {
					t.Errorf("%s: %q", name, text)
				}
			}
		}
		// Leaving keeps its windows and messages; they show while it is away.
		host := a.chatHost()
		a.disconnectRemote()
		a.records.flush()
		b := &App{records: newRecordStore(a.configDir)}
		b.settings = a.settings
		if len(b.chatOf(host)) != 2 || b.windowsOf(host) == nil || b.connOf(host) == nil {
			t.Errorf("kept: %d messages, windows %v", len(b.chatOf(host)), b.windowsOf(host))
		}
		if a.records != nil && bytes.Contains(a.records.get(host, recChat), []byte("写好的文字")) == false {
			t.Error("the chat doesn't read back")
		}
	}
}

// A fresh install offers sign-in and local discovery.
func TestPairingWelcome(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.settings.AccountService = "http://127.0.0.1:1"
	a.page, a.deviceSel = navDevices, "all"
	tt := ui.NewTesterWith(a.View, 1200, 760, ui.TesterOptions{Dark: true})
	tt.SetScale(2)
	for range 3 {
		tt.Frame()
	}
	snap(t, tt, "welcome.png")
	if !tt.HasText("连接你的电脑") || tt.HasText("关联设备") || !tt.HasText("登录 SnowRemote") || tt.HasText("（这台）") {
		t.Fatalf("%v", tt.Texts())
	}
	if tt.HasText("匹配码") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("查找附近的电脑"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	tt.Advance(400 * time.Millisecond)
	snap(t, tt, "add.png")
	if !a.addOpen || !tt.HasText("SSH、VNC、RDP") {
		t.Fatalf("%v", tt.Texts())
	}
	a.addOpen = false
	a.editSSH("")
	for range 3 {
		tt.Frame()
	}
	tt.Advance(400 * time.Millisecond)
	snap(t, tt, "server.png")
	if err := tt.Click("VNC 桌面"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sshForm.kind != 1 || a.sshForm.port != "5900" {
		t.Errorf("VNC: %+v", a.sshForm)
	}
}

// A computer woken for one of its pages opens there once it is up; for another computer's sake nothing opens.
func TestWokenComputerOpensWhatWasAsked(t *testing.T) {
	srv, ep := startFakeHost(t, newFakeComputer(color.RGBA{40, 90, 160, 255}))
	id := srv.HostInfo().HostID
	a, tt := deskWithAway(t, true)
	trustOn(t, a, ep, "886644")
	a.members = append(a.members, devicegroup.Device{ID: id, Name: "Studio", Platform: "mac"})
	a.deviceSel, a.page = "off:"+id, navDevices
	a.waking = map[string]time.Time{id: time.Now()} // as if the packet had just gone out
	a.wakeWant = wakeWish{host: id, page: navChat}
	tt.Frame()
	if a.conn != nil || a.connecting {
		t.Fatal("connected before it was up")
	}
	if !pump(t, tt, 8*time.Second, func() bool {
		a.discovered = []discovery.DiscoveredHost{{Host: protocol.HostInfo{HostID: id, Hostname: "Studio", HasGUI: true}, Endpoint: ep, Source: "tailscale", LastSeen: time.Now().Add(time.Hour)}}
		return a.conn != nil
	}) || a.page != navChat || a.wakeWant.host != "" {
		t.Fatalf("connected %v on page %v, still wants %+v", a.conn != nil, a.page, a.wakeWant)
	}
}

func TestSidebarDeleteComputer(t *testing.T) {
	a, tt := deskWithAway(t, true)
	a.members = nil
	a.authStore.PinHostKey("imac", "test-key")
	if err := a.authStore.TrustApproved("imac", "客厅 iMac", "test-key"); err != nil {
		t.Fatal(err)
	}
	a.authStore.PinHostKey("other", "other-key")
	a.settings.LastUsed = map[string]int64{"imac": 1, "other": 2}
	a.settings.WakeTargets = map[string][]protocol.WakeTarget{"imac": {{}}}
	access := terminalmcp.Access{Enabled: true, Devices: []string{"imac", "other"}}
	if err := terminalmcp.SaveAccess(a.configDir, access); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, action := range []string{"取消", "移除"} {
		if err := tt.RightClick("客厅 iMac"); err != nil {
			t.Fatal(err)
		}
		snap(t, tt, "remove-device-menu.png")
		if err := tt.ChooseMenuItem("移除设备…"); err != nil {
			t.Fatal(err)
		}
		if !pump(t, tt, time.Second, func() bool { return tt.HasText("移除“客厅 iMac”？") }) {
			t.Fatal(tt.Texts())
		}
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		if !a.hasRecords("imac") || len(a.authStore.PinnedHosts()) != 2 {
			t.Fatal("deleted before confirmation")
		}
		if err := tt.Click(action); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
	}
	if rows := a.offlineSidebarComputers(nil); len(rows) != 1 || rows[0].DeviceID != "other" || a.hasRecords("imac") || a.canWake("imac") || a.settings.LastUsed["imac"] != 0 {
		t.Fatalf("after deletion: %+v", rows)
	}
	got, err := terminalmcp.LoadAccess(a.configDir)
	if err != nil || !got.Enabled || !slices.Equal(got.Devices, []string{"other"}) {
		t.Fatal(got, err)
	}
	if r, ok := a.removalOf(sideDevice{kind: devPC, pc: sideComputer{id: "other"}}); !ok || r.hostID != "other" {
		t.Fatal("online computer cannot be deleted")
	}
	if _, ok := a.removalOf(sideDevice{kind: devPC, pc: sideComputer{id: a.authStore.Identity().DeviceID}}); ok {
		t.Fatal("self deletion")
	}
}

// 清除记录 asks first, and takes only that computer's.
func TestClearRecordsFromMenu(t *testing.T) {
	a, tt := deskWithAway(t, true)
	a.writeRecord("other", recConn, savedConn{Route: "x", At: time.Now()})
	if err := tt.RightClick("客厅 iMac"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("清除记录…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("清除“客厅 iMac”的记录？") || !a.hasRecords("imac") {
		t.Fatalf("not asked: %v", tt.Texts())
	}
	tt.Advance(400 * time.Millisecond)
	if err := tt.Click("清除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.hasRecords("imac") || a.screenOf("imac") != nil || a.connOf("other") == nil || a.records.get("other", recConn) == nil {
		t.Error("cleared the wrong records")
	}
}

// With the sidebar away, the computer's name is what switches computers, and is there once.
func TestHiddenSidebarSwitchesFromTheName(t *testing.T) {
	a, tt := deskWithAway(t, true)
	a.sideHidden = true
	tt.Frame()
	tt.Frame()
	snap(t, tt, "side_hidden.png")
	if tt.HasText("选择电脑") || !tt.HasText("切换电脑，当前 客厅 iMac") {
		t.Fatalf("%v", tt.Texts())
	}
	if err := tt.Click("切换电脑，当前 客厅 iMac"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	tt.Advance(400 * time.Millisecond)
	snap(t, tt, "side_hidden_menu.png")
	if !tt.HasText("不在线") || !tt.HasText("添加电脑…") {
		t.Fatalf("no menu: %v", tt.Texts())
	}
	if err := tt.Click("设备互联"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.deviceSel != "all" {
		t.Errorf("设备互联 led to %q", a.deviceSel)
	}
}

func TestSidebarPreviouslyConnectedComputer(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	const id = "0123456789abcdef"
	a.settings.GroupOf = map[string]string{id: "Old group"}
	a.authStore.PinHostKey(id, "test-key")
	if err := a.authStore.TrustApproved(id, "Studio", "test-key"); err != nil {
		t.Fatal(err)
	}
	a.settings.LastUsed = map[string]int64{id: time.Now().Add(-2 * time.Hour).Unix()}
	tt := ui.NewTester(a.renderSidebarDevices, 265, 600)
	defer english.Store(english.Load())
	for lang, status := range map[string]string{"zh": "离线 · 2 小时前", "en": "Offline · 2 hr ago"} {
		setShownLanguage(lang)
		tt.Frame()
		tt.Frame()
		if !tt.HasText("Studio") || !tt.HasText(status) {
			t.Errorf("%s sidebar: %v", lang, tt.Texts())
		}
	}
	a.settings.LastUsed = nil
	setShownLanguage("zh")
	tt.Frame()
	if !tt.HasText("离线") {
		t.Fatalf("without last seen: %v", tt.Texts())
	}
	a.members = []devicegroup.Device{{ID: id, Name: "Office", Platform: "mac"}}
	if rows := a.computerSections()[0].rows; len(rows) != 1 || rows[0].name != "Office" || rows[0].kind != devOffline {
		t.Fatalf("group rows: %+v", rows)
	}
	a.discovered = []discovery.DiscoveredHost{{Host: protocol.HostInfo{HostID: id, Hostname: "Office"}, Endpoint: "192.0.2.1:7890"}}
	if rows := a.computerSections()[0].rows; len(rows) != 1 || rows[0].kind != devPC {
		t.Fatalf("online rows: %+v", rows)
	}
}

func TestSidebarAllKnownComputers(t *testing.T) {
	a := newTestApp(t)
	self := a.authStore.Identity().DeviceID
	a.members = []devicegroup.Device{
		{ID: self, Self: true, Host: true},
		{ID: "group", Name: "Studio", Platform: "mac"},
		{ID: "relay", Name: "Android Lab", Host: true},
		{ID: "tablet", Name: "Study", Platform: "iPadOS"},
	}
	for id, name := range map[string]string{"paired": "Studio", "emulator": "sdk_gphone64_arm64", "phone": "Test iPhone", "tablet": "Study"} {
		if err := a.authStore.TrustApproved(id, name, "test-"+id); err != nil {
			t.Fatal(err)
		}
	}
	a.settings.LastUsed = map[string]int64{"history": 1, self: 1, "group": 1}
	a.settings.WakeTargets = map[string][]protocol.WakeTarget{"sleeping": {{}}}
	a.discovered = []discovery.DiscoveredHost{
		{Host: protocol.HostInfo{HostID: "lan", Hostname: "Studio", HasGUI: true}, Endpoint: "192.0.2.1:7890"},
		{Host: protocol.HostInfo{HostID: "server", Hostname: "Build"}, Source: "tailscale", Endpoint: "192.0.2.2:7890"},
	}
	want := map[string]deviceKind{
		"lan": devPC, "server": devPC, "relay": devOffline,
		"sleeping": devOffline,
	}
	for _, section := range a.computerSections() {
		for _, row := range section.rows {
			id := orderID(row)
			if id == "sleeping" && row.name != tr("未命名设备") {
				t.Errorf("unnamed offline host: %q", row.name)
			}
			if kind, ok := want[id]; !ok || row.kind != kind {
				t.Errorf("unexpected row %q, kind %v", id, row.kind)
			}
			delete(want, id)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing computers: %v", want)
	}
}
