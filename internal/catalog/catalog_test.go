package catalog

import "testing"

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
