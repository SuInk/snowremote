//go:build linux && !android

package uiapp

import (
	"bufio"
	"os/exec"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
)

// Use a private bus: never claim the real desktop's watcher name.
func TestLinuxTrayHost(t *testing.T) {
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("dbus-daemon unavailable")
	}
	cmd := exec.CommandContext(t.Context(), "dbus-daemon", "--session", "--nofork", "--print-address=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Wait() })
	address, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	bus, err := dbus.Connect(address[:len(address)-1])
	if err != nil {
		t.Fatal(err)
	}
	defer bus.Close()
	check := func(want bool) {
		t.Helper()
		if got := linuxTrayHostRegistered(t.Context(), bus); got != want {
			t.Fatalf("host registered: got %v, want %v", got, want)
		}
	}
	check(false)
	const watcher = "org.kde.StatusNotifierWatcher"
	const registered = "IsStatusNotifierHostRegistered"
	props, err := prop.Export(bus, "/StatusNotifierWatcher", prop.Map{watcher: {registered: {Value: false}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bus.RequestName(watcher, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	check(false)
	props.SetMust(watcher, registered, true)
	check(true)
	if _, err := bus.ReleaseName(watcher); err != nil {
		t.Fatal(err)
	}
	check(false)
}

func TestLinuxTrayCloseFallback(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		host, icon, failed, available bool
	}{
		{"starting", false, false, false, false},
		{"no library", true, false, true, false},
		{"panel ready", true, true, false, true},
		{"watcher disappeared", false, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &App{linuxTrayHost: tc.host, trayFailed: tc.failed}
			if tc.icon {
				a.tray = &mygo.Tray{}
			}
			if a.trayAvailable() != tc.available || !a.closeHides(false) || a.closeHides(true) {
				t.Fatal("close should put the window away, using only a reachable tray; quit should exit")
			}
			a.settings.QuitOnClose = true
			if a.closeHides(false) {
				t.Fatal("quit on close ignored")
			}
		})
	}
}

func TestLinuxTrayPreferences(t *testing.T) {
	defer english.Store(english.Load())
	a := &App{tray: &mygo.Tray{}}
	tt := ui.NewTesterWith(func(c *ui.Context) { prefsRows(c, a.stayRow, a.quitRow) }, 860, 300, ui.TesterOptions{})
	for _, tc := range []struct{ lang, stay, minimize, quit string }{
		{"zh-Hans", "关闭窗口后留在系统托盘", "关闭窗口时最小化", "退出 SnowRemote"},
		{"en", "Stay in the system tray when the window closes", "Minimize when the window closes", "Quit SnowRemote"},
	} {
		setShownLanguage(tc.lang)
		for _, active := range []bool{true, false} {
			a.linuxTrayHost = active
			tt.Frame()
			want := tc.minimize
			if active {
				want = tc.stay
			}
			if !tt.HasText(want) || !tt.HasText(tc.quit) {
				t.Fatalf("want %q and %q, got %v", want, tc.quit, tt.Texts())
			}
		}
	}
}
