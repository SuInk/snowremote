package uiapp

import "testing"

func TestInstalledAt(t *testing.T) {
	for _, c := range []struct {
		goos, bundle string
		want         bool
	}{
		{"darwin", "/Applications/AnyRemote.app", true},
		{"darwin", "/Users/me/Applications/AnyRemote.app", true},
		{"darwin", "/Volumes/AnyRemote/AnyRemote.app", false},
		{"darwin", "/Users/me/anyremote/dist/AnyRemote.app", false},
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
