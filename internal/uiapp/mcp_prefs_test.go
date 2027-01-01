package uiapp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
	a.discovered = []discovery.DiscoveredHost{{Host: protocol.HostInfo{HostID: first, Hostname: "Studio", OS: "darwin"}, Endpoint: "192.0.2.11:7890", Source: "lan", LastSeen: time.Now().Add(time.Hour)}}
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
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("Studio · Office") && tt.HasText("Studio · Home") }) || tt.HasText(first) || tt.HasText(second) || !tt.HasText("在线") || !tt.HasText("离线") {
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
	if !tt.HasText("Offline") || !tt.HasText("Online") || !tt.HasText("Access log") || !tt.HasText("MCP · Send input") || !tt.HasText("Succeeded") {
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
	if len(devices) != 2 || devices[0].id != first || !devices[0].checked || !strings.Contains(devices[0].tooltip, first) || !strings.Contains(devices[0].tooltip, "未验证名称：Studio") ||
		devices[1].id != second || devices[1].checked || devices[0].name == devices[1].name {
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
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("未命名设备 (1)") && tt.HasText("未命名设备 (2)") }) {
		t.Fatal(tt.Texts())
	}
	for _, id := range []string{first, second, third} {
		if strings.Contains(strings.Join(tt.Texts(), " "), id) {
			t.Fatal("unexpected ID in device list")
		}
	}
	snap(t, tt, "mcp-inventory.png")
	defer english.Store(english.Load())
	setShownLanguage("en")
	tt.Frame()
	if !tt.HasText("Unnamed device (1)") || !tt.HasText("Unnamed device (2)") {
		t.Fatal(tt.Texts())
	}
	snap(t, tt, "mcp-inventory-en.png")
}
