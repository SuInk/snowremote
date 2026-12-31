//go:build darwin && !ios

package uiapp

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func legacyMacInstall(t *testing.T) (*bundleRename, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "test user's 家")
	old := filepath.Join(home, "Applications/AnyRemote.app")
	exe := filepath.Join(old, "Contents/MacOS/SnowRemote")
	if err := os.MkdirAll(filepath.Dir(exe), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("current executable"), 0755); err != nil {
		t.Fatal(err)
	}
	plist := `<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.snowremote.app</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(old, "Contents/Info.plist"), []byte(plist), 0644); err != nil {
		t.Fatal(err)
	}
	plan := planBundleRename(exe, home)
	if plan == nil {
		t.Fatal("missed the installed app")
	}
	mygo.App.SetPath(mygo.PathUserData, root)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, "") })
	return plan, home
}

func TestBundleRenameWaitsForIdleAndRunsOnce(t *testing.T) {
	r, home := legacyMacInstall(t)
	oldBusy, oldPoll := updateBusy, idlePollEvery
	t.Cleanup(func() { updateBusy, idlePollEvery = oldBusy, oldPoll })
	polls := 0
	updateBusy = func() bool { polls++; return polls < 3 }
	idlePollEvery = time.Millisecond
	if err := r.whenIdle(func() error {
		if polls != 3 {
			t.Fatal("moved an active session")
		}
		return r.move(r.old, r.new)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(r.old); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old name remains: %v", err)
	}
	exe := filepath.Join(home, "Applications/SnowRemote.app/Contents/MacOS/SnowRemote")
	if b, err := os.ReadFile(exe); err != nil || string(b) != "current executable" {
		t.Fatalf("moved executable: %q, %v", b, err)
	}
	if planBundleRename(exe, home) != nil {
		t.Fatal("would restart a second time")
	}
	if err := r.move(r.new, r.old); err != nil {
		t.Fatalf("cannot undo the rename on canceled quit: %v", err)
	}
}

func TestBundleRenameNeverOverwrites(t *testing.T) {
	for _, kind := range []string{"empty directory", "dangling symlink", "existing app", "replaced source"} {
		t.Run(kind, func(t *testing.T) {
			r, _ := legacyMacInstall(t)
			var err error
			switch kind {
			case "empty directory":
				err = os.Mkdir(r.new, 0755)
			case "dangling symlink":
				err = os.Symlink("absent", r.new)
			case "existing app":
				err = os.MkdirAll(filepath.Join(r.new, "Contents"), 0755)
			case "replaced source":
				if err = os.Rename(r.old, r.old+".backup"); err == nil {
					err = os.Mkdir(r.old, 0755)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			before, _ := os.Lstat(r.new)
			if err := r.move(r.old, r.new); err == nil {
				t.Fatal("moved despite a path conflict")
			}
			if _, err := os.Lstat(r.old); err != nil {
				t.Fatal(err)
			}
			if after, _ := os.Lstat(r.new); before != nil && !os.SameFile(before, after) {
				t.Fatal("changed existing destination")
			}
		})
	}
}

func TestBundleRenameSkipsUnrelatedInstalls(t *testing.T) {
	r, home := legacyMacInstall(t)
	exe := filepath.Join(r.old, "Contents/MacOS/SnowRemote")
	if planBundleRename(exe, home+"-other") != nil {
		t.Fatal("migrated an app outside the two Applications folders")
	}
	backup := r.old + ".backup"
	if err := os.Rename(r.old, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(backup, r.old); err != nil {
		t.Fatal(err)
	}
	if planBundleRename(exe, home) != nil {
		t.Fatal("followed a symlink to a backup")
	}
}

func TestBundleRenameSkipsStagedUpdateOrWrongApp(t *testing.T) {
	for _, kind := range []string{"automatic", "manual", "other bundle ID"} {
		t.Run(kind, func(t *testing.T) {
			r, _ := legacyMacInstall(t)
			switch kind {
			case "automatic":
				if err := os.WriteFile(updatePath("update-pending.json"), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "manual":
				r.blocked.Store(true)
			default:
				plist := `<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>example.other</string></dict></plist>`
				if err := os.WriteFile(filepath.Join(r.old, "Contents/Info.plist"), []byte(plist), 0644); err != nil {
					t.Fatal(err)
				}
			}
			err := r.whenIdle(func() error { t.Fatal("should not rename"); return nil })
			if (err != nil) != (kind == "other bundle ID") {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}

func TestBundleRenameRelaunchArguments(t *testing.T) {
	orig, hidden := os.Args, windowHidden.Load()
	t.Cleanup(func() { os.Args = orig; windowHidden.Store(hidden) })
	os.Args = []string{"SnowRemote", "-install-update", "-updated-from=0.2.23", "-hidden", "-connect", "test.local:1234"}
	windowHidden.Store(true)
	if got := reopenArgs(""); !slices.Equal(got, []string{"-connect", "test.local:1234", "-hidden"}) {
		t.Fatalf("unexpected relaunch arguments %v", got)
	}
}
