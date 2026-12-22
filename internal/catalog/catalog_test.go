package catalog

import (
	"testing"

	"anyremote/internal/protocol"
)

func TestBuiltinPresetsAndSystemShell(t *testing.T) {
	r := NewRegistry()
	if sh := r.ResolveCLICommand("shell"); sh == "" {
		t.Fatal("expected ResolveCLICommand(\"shell\") to find a system shell")
	}
	snap := r.Snapshot(nil)
	if len(snap) == 0 {
		t.Fatal("expected non-empty preset snapshot")
	}
	foundShell := false
	for _, e := range snap {
		if e.ID == "shell" {
			foundShell = true
			if !e.InstalledCLI {
				t.Errorf("expected shell preset InstalledCLI=true, got CLIPath=%q", e.CLIPath)
			}
		}
	}
	if !foundShell {
		t.Fatal("missing shell preset in snapshot")
	}
}

// An installed app's ID is the one its windows get, so that a phone finds the app it opened.
func TestAppIDMatchesSnapshot(t *testing.T) {
	r := NewRegistry()
	for _, bid := range []string{"com.apple.TextEdit", "com.microsoft.VSCode"} {
		id := r.AppID(bid)
		found := false
		for _, a := range r.Snapshot([]protocol.WindowInfo{{WindowID: 7, AppName: "Some App", BundleID: bid}}) {
			if len(a.Windows) == 1 {
				found = true
				if a.ID != id {
					t.Errorf("%s: AppID %q, its windows are under %q", bid, id, a.ID)
				}
			}
		}
		if !found {
			t.Errorf("%s: no app has the window", bid)
		}
	}
}
