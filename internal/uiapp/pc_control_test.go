package uiapp

import (
	"context"
	"image/color"
	"slices"
	"strconv"
	"strings"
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
		short, spaced   string
		wantKey, wantMs string // "": not offered
	}{
		{"darwin", "k", cmd, "⌘K", "⌘ + K", "k", "cmd"},
		{"darwin", "enter", cmd, "⌘⏎", "⌘ + Enter", "enter", "cmd"},
		{"darwin", "c", []string{"ctrl"}, "⌃C", "Ctrl + C", "c", "ctrl"},
		{"darwin", "z", []string{"cmd", "shift"}, "⌘⇧Z", "⌘ + Shift + Z", "z", "cmd shift"},
		{"darwin", "tab", cmd, "⌘Tab", "⌘ + Tab", "tab", "cmd"},
		{"", "k", cmd, "⌘K", "⌘ + K", "k", "cmd"}, // it doesn't say its system
		{"windows", "k", cmd, "Ctrl+K", "Ctrl + K", "k", "cmd"},
		{"windows", "enter", cmd, "Ctrl+Enter", "Ctrl + Enter", "enter", "cmd"},
		{"windows", "escape", nil, "Esc", "Esc", "escape", ""},
		{"windows", "tab", cmd, "Alt+Tab", "Alt + Tab", "tab", "alt"},
		{"windows", "space", cmd, "Win+S", "Win + S", "s", "win"},
		{"windows", "z", []string{"cmd", "shift"}, "Ctrl+Y", "Ctrl + Y", "y", "cmd"},
		{"linux", "z", []string{"cmd", "shift"}, "Ctrl+Shift+Z", "Ctrl + Shift + Z", "z", "cmd shift"},
		{"linux", "tab", cmd, "Alt+Tab", "Alt + Tab", "tab", "alt"},
	} {
		if got := comboLabel(tc.os, false, tc.key, tc.mods...); got != tc.short {
			t.Errorf("%s %v+%s: %q, want %q", tc.os, tc.mods, tc.key, got, tc.short)
		}
		if got := comboLabel(tc.os, true, tc.key, tc.mods...); got != tc.spaced {
			t.Errorf("%s %v+%s: %q, want %q", tc.os, tc.mods, tc.key, got, tc.spaced)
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

// A computer on nobody's account asks the other one's person, as a phone does: both show the same
// digits, and the answer (or giving up) ends the wait.
func TestDesktopAsksToConnect(t *testing.T) {
	for _, answer := range []string{"allow", "deny", "cancel"} {
		t.Run(answer, func(t *testing.T) {
			srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), Platform: newFakeComputer(color.RGBA{40, 90, 160, 255})})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if err := srv.Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer srv.Shutdown()
			srv.SetAccess(true, false)
			srv.SetAccountOnly(true)
			srv.SetLANAsking(true)
			asked, say, ended := make(chan string, 1), make(chan bool, 1), make(chan struct{})
			srv.SetPairingApprover(func(ctx context.Context, r host.PairingRequest) bool {
				defer close(ended)
				asked <- r.Code
				select {
				case ok := <-say:
					return ok
				case <-ctx.Done():
					return false
				}
			})

			a, err := New(Options{ConfigDir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			defer a.cleanup()
			tt := ui.NewTesterWith(a.View, 1280, 820, ui.TesterOptions{Dark: true})
			a.connectToEndpoint(hostEP(srv))
			var code string
			select {
			case code = <-asked:
			case <-time.After(5 * time.Second):
				t.Fatal("the other computer wasn't asked")
			}
			if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText(code) }) {
				t.Fatalf("the digits %s aren't shown: %v", code, tt.Texts())
			}
			saveSnap(t, tt, "asking.png")
			switch answer {
			case "allow":
				say <- true
				if !pump(t, tt, 5*time.Second, func() bool { return a.conn != nil }) {
					t.Fatalf("not connected: %q", a.failedMsg)
				}
			case "deny":
				say <- false
				if !pump(t, tt, 5*time.Second, func() bool { return a.failedMsg == "电脑上拒绝了这台设备" }) {
					t.Fatalf("the refusal isn't told: %q", a.failedMsg)
				}
			case "cancel":
				if err := tt.Click("取消"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				select {
				case <-ended:
				case <-time.After(10 * time.Second):
					t.Fatal("the question stayed up on the other computer")
				}
				if a.conn != nil || a.connecting {
					t.Fatal("still connecting")
				}
			}
			if !pump(t, tt, time.Second, func() bool { return !tt.HasText(code) }) {
				t.Fatal("the digits stayed up")
			}
		})
	}
}

func hostEP(srv *host.Server) string {
	return "127.0.0.1:" + strconv.Itoa(srv.Port())
}
