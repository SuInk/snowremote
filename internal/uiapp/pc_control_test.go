package uiapp

import (
	"context"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/host"
)

// A Windows keyboard on a Mac: Ctrl+C is ⌘C there. Between two PCs, or two Macs, keys go as they are,
// the Windows key too.
func TestPCKeyboardOnMac(t *testing.T) {
	defer func(was string) { localOS = was }(localOS)
	for _, tc := range []struct {
		here, there string
		held        ui.Modifiers
		want        []string
	}{
		{"windows", "darwin", ui.Ctrl, []string{"cmd"}},
		{"linux", "darwin", ui.Ctrl | ui.Shift, []string{"cmd", "shift"}},
		{"windows", "darwin", ui.Super, []string{"ctrl"}},
		{"windows", "windows", ui.Ctrl, []string{"ctrl"}},
		{"windows", "windows", ui.Super, []string{"win"}},
		{"windows", "linux", ui.Super | ui.Shift, []string{"win", "shift"}},
		{"darwin", "darwin", ui.Ctrl, []string{"ctrl"}},
		{"darwin", "windows", ui.Super, []string{"cmd"}},
	} {
		localOS = tc.here
		a := &App{}
		a.snapshot.Host.OS = tc.there
		if got := a.remoteMods(tc.held); !slices.Equal(got, tc.want) {
			t.Errorf("%s on %s: %v, want %v", tc.here, tc.there, got, tc.want)
		}
	}
}

// The shortcuts offered are the connected computer's own, in name and in what is pressed.
func TestShortcutsAreTheComputersOwn(t *testing.T) {
	cmd := []string{"cmd"}
	for _, tc := range []struct {
		os, key         string
		mods            []string
		label           string
		wantKey, wantMs string // "": not offered
	}{
		{"darwin", "k", cmd, "⌘ + K", "k", "cmd"},
		{"darwin", "enter", cmd, "⌘ + Enter", "enter", "cmd"},
		{"darwin", "c", []string{"ctrl"}, "Ctrl + C", "c", "ctrl"},
		{"darwin", "z", []string{"cmd", "shift"}, "⌘ + Shift + Z", "z", "cmd shift"},
		{"darwin", "tab", cmd, "⌘ + Tab", "tab", "cmd"},
		{"", "k", cmd, "⌘ + K", "k", "cmd"}, // it doesn't say its system
		{"windows", "k", cmd, "Ctrl + K", "k", "cmd"},
		{"windows", "enter", cmd, "Ctrl + Enter", "enter", "cmd"},
		{"windows", "escape", nil, "Esc", "escape", ""},
		{"windows", "tab", cmd, "Alt + Tab", "tab", "alt"},
		{"windows", "space", cmd, "Win + S", "s", "win"},
		{"windows", "z", []string{"cmd", "shift"}, "Ctrl + Y", "y", "cmd"},
		{"linux", "z", []string{"cmd", "shift"}, "Ctrl + Shift + Z", "z", "cmd shift"},
		{"linux", "tab", cmd, "Alt + Tab", "tab", "alt"},
	} {
		if got := comboLabel(tc.os, tc.key, tc.mods...); got != tc.label {
			t.Errorf("%s %v+%s: %q, want %q", tc.os, tc.mods, tc.key, got, tc.label)
		}
		key, mods, ok := remoteCombo(tc.os, tc.key, tc.mods)
		if !ok || key != tc.wantKey || strings.Join(mods, " ") != tc.wantMs {
			t.Errorf("%s %v+%s presses %v+%s, %v", tc.os, tc.mods, tc.key, mods, key, ok)
		}
	}
	if _, _, ok := remoteCombo("linux", "space", cmd); ok {
		t.Error("Linux has no one shortcut for searching")
	}
	a := &App{}
	if mac, linux := len(a.menuBarShortcuts("darwin")), len(a.menuBarShortcuts("linux")); mac != 5 || linux != 4 {
		t.Errorf("menu bar shortcuts: %d and %d", mac, linux)
	}
	if got := a.menuBarShortcuts("windows")[0].Label; got != "发送 Ctrl + K（AI / 命令面板）" {
		t.Errorf("menu bar on Windows: %q", got)
	}
}

// Manual LAN connections can ask once. A denial must stay final, and a
// host with requests disabled must show pairing guidance without asking.
func TestDesktopShowsPairingGuidance(t *testing.T) {
	for _, tc := range []struct {
		name string
		ask  bool
		want string
	}{
		{"disabled", false, "匹配码"},
		{"denied", true, "拒绝"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := startHost(t, host.Config{Platform: newFakeComputer(color.RGBA{40, 90, 160, 255})})
			srv.SetAccess(true, false)
			srv.SetAccountOnly(true)
			srv.SetLANAsking(tc.ask)
			var asked atomic.Int32
			srv.SetPairingApprover(func(context.Context, host.PairingRequest) bool {
				asked.Add(1)
				return false
			})
			a := newTestApp(t)
			a.simulateMobile = false
			tt := ui.NewTesterWith(a.View, 1280, 820, ui.TesterOptions{Dark: true})
			a.connectToEndpoint(hostEP(srv))
			if !pump(t, tt, 5*time.Second, func() bool { return a.failedMsg != "" }) ||
				!strings.Contains(a.failedMsg, tc.want) || strings.Contains(a.failedMsg, "TestFlight") ||
				a.conn != nil || a.askingCode != "" || a.reconnecting {
				t.Fatalf("expected %q without retry, got %q", tc.want, a.failedMsg)
			}
			if n := asked.Load(); (n == 1) != tc.ask || n > 1 {
				t.Fatalf("LAN requests enabled=%v, got %d prompts", tc.ask, n)
			}
		})
	}
}

func hostEP(srv *host.Server) string {
	return "127.0.0.1:" + strconv.Itoa(srv.Port())
}
