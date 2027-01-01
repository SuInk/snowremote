package uiapp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
	"anyremote/internal/sshconn"
	"anyremote/internal/terminalmcp"
)

func TestMCPSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	a, tt := adminApp(t)
	const id = "0123456789abcdef"
	a.authStore.PinHostKey(id, "example-key")
	if err := a.authStore.TrustApproved(id, "Studio", "example-key"); err != nil {
		t.Fatal(err)
	}
	h, err := a.sshStore().Save(sshconn.Host{Name: "Build server", Addr: "build.example", User: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.sshStore().Save(sshconn.Host{Name: "Desktop only", Addr: "desktop.example", Kind: sshconn.KindVNC})
	if err != nil {
		t.Fatal(err)
	}
	a.OpenPreferences()
	wait := func(fn func() bool) {
		t.Helper()
		if !pump(t, tt, 5*time.Second, fn) {
			t.Fatalf("settings: %v", tt.Texts())
		}
	}
	click := func(text string) {
		t.Helper()
		if err := tt.Click(text); err != nil {
			t.Fatalf("%s: %v (%v)", text, err, tt.Texts())
		}
		tt.Frame()
	}
	wait(func() bool { return tt.HasText("MCP") })
	click("MCP")
	wait(func() bool {
		return a.mcpPrefs != nil && !a.mcpPrefs.clients[terminalmcp.Codex].busy && !a.mcpPrefs.clients[terminalmcp.ClaudeCode].busy
	})
	if a.mcpPrefs.access.Enabled || tt.HasText("Desktop only") {
		t.Fatalf("default: %v", tt.Texts())
	}
	for _, path := range []string{"config.toml", ".claude.json"} {
		if _, err := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(err) {
			t.Fatalf("opened settings wrote %s", path)
		}
	}
	click("MCP 总开关")
	click("Studio")
	click("Build server")
	wait(func() bool {
		return a.mcpPrefs.access.Enabled && slices.Contains(a.mcpPrefs.access.Devices, id) && a.mcpPrefs.access.SSH[h.ID] == h.Target()
	})
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	snap(t, tt, "mcp-enabled.png")
	click("复制安装提示词")
	entry, err := terminalmcp.LaunchJSON(a.configDir)
	if err != nil || !strings.HasSuffix(tt.Clipboard(), entry) || !strings.Contains(tt.Clipboard(), "-settings") || strings.Contains(tt.Clipboard(), h.Target()) || strings.Contains(tt.Clipboard(), id) {
		t.Fatal("prompt must contain only setup instructions and the settings launch entry")
	}
	for _, client := range []terminalmcp.Client{terminalmcp.Codex, terminalmcp.ClaudeCode} {
		click("接入 " + string(client))
		wait(func() bool { return a.mcpPrefs.clients[client].registered })
	}
	snap(t, tt, "mcp-registered.png")
	click("Studio")
	click("MCP 总开关")
	got, err := terminalmcp.LoadAccess(a.configDir)
	if err != nil || got.Enabled || len(got.Devices) != 0 || got.SSH[h.ID] != h.Target() {
		t.Fatalf("after turning off %+v, %v", got, err)
	}
	tt.SetSize(430, 780)
	wait(func() bool { return !a.desktop && tt.HasText("启用 MCP") && tt.HasText("已暂停") })
	snap(t, tt, "mcp-narrow.png")
}

func TestMCPSameName(t *testing.T) {
	a, tt := adminApp(t)
	tt.SetSize(1100, 1150)
	const first, second = "0123456789abcdef", "abcdef0123456789"
	for _, id := range []string{first, second} {
		a.authStore.PinHostKey(id, "test-"+id)
		if err := a.authStore.TrustApproved(id, "Studio", "test-"+id); err != nil {
			t.Fatal(err)
		}
	}
	if err := terminalmcp.SaveAccess(a.configDir, terminalmcp.Access{Enabled: true, Devices: []string{first, second}}); err != nil {
		t.Fatal(err)
	}
	a.settings.GroupOf = map[string]string{first: "Office", second: "Home"}
	a.settings.LastUsed = map[string]int64{second: time.Date(2026, 1, 2, 13, 42, 0, 0, time.Local).Unix()}
	a.discovered = []discovery.DiscoveredHost{{Host: protocol.HostInfo{HostID: first, Hostname: "Studio", OS: "darwin", HasGUI: true}, Endpoint: "192.0.2.11:7890", Source: "lan", LastSeen: time.Now().Add(time.Hour)}}
	a.OpenPreferences()
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("MCP") }) {
		t.Fatal(tt.Texts())
	}
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	click("MCP")
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("Studio · Office") && tt.HasText("Studio · Home") }) || tt.HasText(first) || tt.HasText(second) || !tt.HasText("在线 · 局域网") || !tt.HasText("离线") {
		t.Fatal(tt.Texts())
	}
	click("Studio · Office")
	got, err := terminalmcp.LoadAccess(a.configDir)
	if err != nil || !slices.Equal(got.Devices, []string{second}) {
		t.Fatal(got, err)
	}
	a.mcpPrefs.events = []terminalmcp.AccessEvent{{Time: time.Now(), Client: "MCP", Action: "terminal_write", OK: true, Target: terminalmcp.TargetTag("host:" + second)}}
	defer english.Store(english.Load())
	setShownLanguage("en")
	tt.Frame()
	if !tt.HasText("Offline") || !tt.HasText("Online · Local network") || !tt.HasText("Access log") || !tt.HasText("MCP · Send input") || !tt.HasText("Succeeded") {
		t.Fatal(tt.Texts())
	}
}

func TestMCPDeviceInventory(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	a, tt := adminApp(t)
	const first, second, third = "0123456789abcdef", "abcdef0123456789", "123456789abcdef0"
	a.authStore.PinHostKey(first, "test-first")
	a.authStore.PinHostKey(second, "test-second")
	for _, id := range []string{first, third, a.authStore.Identity().DeviceID} {
		a.discovered = append(a.discovered, discovery.DiscoveredHost{Host: protocol.HostInfo{HostID: id, Hostname: "Studio", OS: "linux"}, Endpoint: "192.0.2.11:7890", Source: "lan", LastSeen: time.Now().Add(time.Hour)})
	}
	devices, _ := a.mcpChoices(terminalmcp.Access{Devices: []string{first, third}})
	byID := map[string]mcpChoice{}
	for _, d := range devices {
		byID[d.id] = d
	}
	if len(devices) != 2 || !byID[first].checked || !strings.Contains(byID[first].tooltip, first) || byID[first].name != "Studio" || !byID[first].unverified ||
		byID[second].checked || byID[second].name != "未命名设备" {
		t.Fatalf("choices: %+v", devices)
	}
	tt.SetSize(430, 950)
	a.OpenPreferences()
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("MCP") }) {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("MCP"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Studio") && tt.HasText("名称未验证") && tt.HasText("未命名设备")
	}) {
		t.Fatal(tt.Texts())
	}
	for _, id := range []string{first, second, third} {
		if strings.Contains(strings.Join(tt.Texts(), " "), id) {
			t.Fatal("unexpected ID in device list")
		}
	}
	if !tt.HasText("官方网站") || !tt.HasText("开源仓库") || !tt.HasText("snowremote.com") || !tt.HasText("github.com/SuInk/snowremote") {
		t.Fatalf("missing project links: %v", tt.Texts())
	}
	snap(t, tt, "mcp-inventory.png")
	defer english.Store(english.Load())
	setShownLanguage("en")
	tt.Frame()
	if !tt.HasText("Studio") || !tt.HasText("Unverified name") || !tt.HasText("Unnamed device") {
		t.Fatal(tt.Texts())
	}
	if !tt.HasText("Website") || !tt.HasText("GitHub repository") {
		t.Fatalf("missing project links: %v", tt.Texts())
	}
	snap(t, tt, "mcp-inventory-en.png")
}

func TestMCPNamesDoNotMoveAccess(t *testing.T) {
	a := newTestApp(t)
	const oldID, newID = "old-studio", "new-studio"
	a.authStore.PinAuthenticatedHost(oldID, "old-key", "Studio")
	a.authStore.PinHostKey(newID, "new-key")
	a.discovered = []discovery.DiscoveredHost{{Host: protocol.HostInfo{HostID: newID, Hostname: "Studio"}, Endpoint: "192.0.2.11:7890"}}
	access := terminalmcp.Access{Devices: []string{oldID}}
	for _, verified := range []bool{false, true} {
		if verified {
			a.authStore.PinAuthenticatedHost(newID, "new-key", "Studio")
		}
		devices, _ := a.mcpChoices(access)
		if len(devices) != 2 || devices[0].id != newID || devices[1].id != oldID {
			t.Fatal(devices)
		}
		for _, d := range devices {
			if d.checked != (d.id == oldID) || (d.device.kind == devPC) != (d.id == newID) || d.name != "Studio" || d.unverified != (!verified && d.id == newID) {
				t.Fatalf("unexpected choice: %+v", d)
			}
		}
	}
}

func TestMCPFollowsSidebarRename(t *testing.T) {
	a := newTestApp(t)
	const id = "studio"
	a.authStore.PinAuthenticatedHost(id, "test-key", "Original")
	a.discovered = []discovery.DiscoveredHost{{Host: protocol.HostInfo{HostID: id}, Endpoint: "192.0.2.11:7890"}}
	for _, next := range []string{"Office", "Office.local", "Original"} {
		a.discovered[0].Host.Hostname = next
		sidebar := a.computerSections()[0].rows[0]
		choices, _ := a.mcpChoices(terminalmcp.Access{Devices: []string{id}})
		if len(choices) != 1 || choices[0].name != sidebar.name || choices[0].name != next || !choices[0].checked || choices[0].unverified != (next != "Original") {
			t.Fatalf("sidebar %q, choices %+v", sidebar.name, choices)
		}
	}
}

func TestMCPComputerRows(t *testing.T) {
	a := newTestApp(t)
	a.settings.DeviceSort = sortOnline
	now := time.Now()
	a.settings.LastUsed = map[string]int64{"old": now.Add(-48 * time.Hour).Unix(), "work": now.Add(-12 * time.Minute).Unix()}
	for id, name := range map[string]string{"desk": "Desk", "lab": "Lab", "old": "Desk", "work": "Workshop"} {
		a.authStore.PinAuthenticatedHost(id, "test-"+id, name)
	}
	a.discovered = []discovery.DiscoveredHost{
		{Host: protocol.HostInfo{HostID: "desk", Hostname: "Desk", HasGUI: true}, Endpoint: "192.0.2.1:7890"},
		{Host: protocol.HostInfo{HostID: "lab", Hostname: "Lab", HasGUI: true}, Endpoint: "192.0.2.2:7890"},
	}
	a.remotePeekAt = map[string]remotePreview{"192.0.2.2:7890": {host: "lab", lockedAt: now}}
	a.mcpPrefs = &mcpPreferences{access: terminalmcp.Access{Devices: []string{"old", "work"}}}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		choices, _ := a.mcpChoices(a.mcpPrefs.access)
		ui.Column(c).Fill().Padding(20).Background(c.Theme().Background).Children(func() {
			a.mcpChoiceGroup(c, tr("允许访问的设备"), "", choices, false)
		})
	}, 760, 292, ui.TesterOptions{Dark: true})
	tt.SetScale(2)
	defer english.Store(english.Load())
	for _, tc := range []struct {
		lang   string
		labels []string
	}{
		{"zh", []string{"在线 · 局域网", "已锁屏 · 局域网", "离线 · 2 天前", "离线 · 12 分钟前"}},
		{"en", []string{"Online · Local network", "Screen locked · Local network", "Offline · 2 days ago", "Offline · 12 min ago"}},
	} {
		setShownLanguage(tc.lang)
		tt.Frame()
		tt.Frame()
		for _, label := range tc.labels {
			if !tt.HasText(label) {
				t.Fatalf("missing %q in %v", label, tt.Texts())
			}
		}
		snap(t, tt, "mcp-computers-"+tc.lang+".png")
	}
	r, ok := tt.Find("Online · Local network")
	if !ok {
		t.Fatal("missing online computer")
	}
	tt.ClickAt(r.X+2, r.Y+2)
	tt.Frame()
	if !slices.Contains(a.mcpPrefs.access.Devices, "desk") || !slices.Contains(a.mcpPrefs.access.Devices, "old") {
		t.Fatal(a.mcpPrefs.access.Devices)
	}
}
