package uiapp

import (
	"errors"
	"os"
	"testing"
)

func TestInstalledAt(t *testing.T) {
	for _, c := range []struct {
		goos, bundle string
		want         bool
	}{
		{"darwin", "/Applications/SnowRemote.app", true},
		{"darwin", "/Users/me/Applications/SnowRemote.app", true},
		{"darwin", "/Volumes/SnowRemote/SnowRemote.app", false},
		{"darwin", "/Users/me/anyremote/dist/SnowRemote.app", false},
		{"darwin", "", false},
		{"windows", "", true},
		{"linux", "", true},
	} {
		if got := installedAt(c.goos, c.bundle); got != c.want {
			t.Errorf("installedAt(%q, %q) = %v", c.goos, c.bundle, got)
		}
	}
}

// Not an installed app (this test), nothing is turned on, and it is still to be done once installed.
func TestOpenAtLoginByDefaultOnlyInstalled(t *testing.T) {
	a := newTestApp(t)
	a.OpenAtLoginByDefault()
	if a.settings.LoginItemSet {
		t.Fatal("marked as done by an app that isn't installed")
	}
}

type testLoginSystem struct {
	enabled, blocked bool
	writes           int
	err              error
}

func (f *testLoginSystem) OpenAtLogin() bool { return f.enabled }
func (f *testLoginSystem) SetOpenAtLogin(on bool) error {
	f.writes++
	if !f.blocked && f.err == nil {
		f.enabled = on
	}
	return f.err
}

func TestUpgradePreservesLoginAndHostSettings(t *testing.T) {
	for _, on := range []bool{true, false} {
		for _, off := range []bool{true, false} {
			dir := t.TempDir()
			host := "false"
			if off {
				host = "true"
			}
			old := `{"login_item_set":true,"account_user":"old","host_off":` + host + `,"account_control_off":true}`
			if err := os.WriteFile(settingsFilePath(dir), []byte(old), 0600); err != nil {
				t.Fatal(err)
			}
			a := &App{configDir: dir, settings: loadUserSettings(dir)}
			sys := &testLoginSystem{enabled: on}
			if err := a.initLoginItem(sys); err != nil {
				t.Fatal(err)
			}
			a.saveSettings()
			cfg := loadUserSettings(dir)
			if sys.writes != 0 || sys.enabled != on || !cfg.LoginItemSet || cfg.HostOff != off || !cfg.AccountControlOff {
				t.Fatalf("changed login or control preference on upgrade (on=%v, host disabled=%v)", on, off)
			}
		}
	}
}

func TestLoginRegistrationReflectsSystemState(t *testing.T) {
	a := &App{configDir: t.TempDir()}
	sys := &testLoginSystem{err: errors.New("registration failed")}
	if a.initLoginItem(sys) == nil || a.openAtLogin() || loadUserSettings(a.configDir).LoginItemSet {
		t.Fatal("failed install recorded as enabled")
	}
	sys.err = nil
	if err := a.initLoginItem(sys); err != nil || !a.openAtLogin() || !loadUserSettings(a.configDir).LoginItemSet {
		t.Fatal("registration retry failed", err)
	}
	sys.blocked = true
	if a.changeLoginItem(sys, false) == nil || !a.openAtLogin() {
		t.Fatal("showed disabled when system kept the login item")
	}
	sys.blocked = false
	if err := a.changeLoginItem(sys, false); err != nil || a.openAtLogin() {
		t.Fatal("failed to disable login item", err)
	}
	a.settings = loadUserSettings(a.configDir)
	if err := a.initLoginItem(sys); err != nil || sys.enabled {
		t.Fatal("re-enabled disabled login item on restart", err)
	}
}

func TestHostRetryRespectsOptOut(t *testing.T) {
	a := &App{hostKeep: true, settings: UserSettings{HostOff: true}, localHostErr: "unchanged"}
	a.retryEmbeddedHost()
	if a.localHost != nil || a.localHostErr != "unchanged" {
		t.Fatal("retried after host was disabled")
	}
}

func TestLoginTrayPreference(t *testing.T) {
	for _, c := range []struct{ on, tray, blocked, quit bool }{
		{true, true, false, false}, {true, true, true, true}, {false, true, false, true}, {true, false, false, true},
	} {
		a := newTestApp(t)
		a.settings.QuitOnClose = true
		system := &testLoginSystem{blocked: c.blocked}
		err := a.changeLoginPreference(system, c.on, c.tray)
		if (err != nil) != c.blocked || a.settings.QuitOnClose != c.quit {
			t.Fatalf("case %+v: quit=%v err=%v", c, a.settings.QuitOnClose, err)
		}
	}
}
