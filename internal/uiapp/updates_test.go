package uiapp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func TestAutoInstallLimitsRepeatedDownloads(t *testing.T) {
	mygo.App.SetPath(mygo.PathUserData, t.TempDir())
	original, busy, prefs, attempts := runInstallUpdate, updateBusy, updPrefs, autoAttempts
	t.Cleanup(func() {
		runInstallUpdate, updateBusy, updPrefs, autoAttempts = original, busy, prefs, attempts
		mygo.App.SetPath(mygo.PathUserData, "")
	})
	updateBusy, updPrefs, autoAttempts = nil, updatePrefs{}, nil
	var calls []string
	runInstallUpdate = func(_ context.Context, up *mygo.Update, progress func(int64, int64)) error {
		calls = append(calls, up.Version)
		progress(25000000, 25000000)
		return errors.New("simulated install failure after download")
	}
	start := time.Unix(1700000000, 0)
	up := &mygo.Update{Version: "9.0.0"}
	for i := range 48 {
		autoAttempts = nil // simulate relaunches, including into the old executable
		autoInstall(up, start.Add(time.Duration(i)*30*time.Minute))
		if i == 1 && len(calls) != 1 {
			t.Fatalf("retried before an hour: %v", calls)
		}
	}
	if len(calls) != 3 {
		t.Fatalf("expected three automatic attempts in 24h, got %v", calls)
	}
	later := start.Add(23*time.Hour + 45*time.Minute)
	next := &mygo.Update{Version: "9.0.1"}
	updPrefs.ManualInstall = true
	autoInstall(next, later)
	if len(calls) != 3 {
		t.Fatal("downloaded while automatic installation was disabled")
	}
	updPrefs.ManualInstall = false
	autoInstall(next, later)
	autoAttempts = nil
	autoInstall(up, later)
	autoInstall(up, start.Add(24*time.Hour))
	if !slices.Equal(calls, []string{"9.0.0", "9.0.0", "9.0.0", "9.0.1", "9.0.0"}) {
		t.Fatalf("wrong per-version rolling limit: %v", calls)
	}
}

func TestRelaunchArgs(t *testing.T) {
	got := relaunchArgs([]string{"-no-local-host", "-install-update", "--install-update=true", "-updated-from=1.0.0", "-hidden", "-connect", "mac:7890"}, "1.0.1")
	want := []string{"-no-local-host", "-connect", "mac:7890", "-updated-from=1.0.1"}
	if !slices.Equal(got, want) {
		t.Fatalf("relaunchArgs = %q, want %q", got, want)
	}
}

// feedDir finds the manifest of this platform and the files the manifest
// names by base name, in a folder or behind an http URL.
func TestFeedDir(t *testing.T) {
	dir := t.TempDir()
	manifest := "update-" + runtime.GOOS + "-" + runtime.GOARCH + ".json"
	os.WriteFile(filepath.Join(dir, manifest), []byte(`{"version":"9.9.9"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "anyremote-9.9.9-darwin-arm64.tar.gz"), []byte("archive"), 0o644)
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	for _, src := range []feedDir{feedDir(dir), feedDir(srv.URL), feedDir(srv.URL + "/")} {
		read := func(open func() (io.ReadCloser, error)) string {
			t.Helper()
			r, err := open()
			if err != nil {
				t.Fatalf("%s: %v", src, err)
			}
			defer r.Close()
			b, _ := io.ReadAll(r)
			return string(b)
		}
		if got := read(func() (io.ReadCloser, error) { return src.Manifest(context.Background(), false) }); got != `{"version":"9.9.9"}` {
			t.Errorf("%s: manifest = %q", src, got)
		}
		// The manifest names the published URL; the file comes from the feed.
		got := read(func() (io.ReadCloser, error) {
			return src.Open(context.Background(), "https://dl.snowremote.com/anyremote/anyremote-9.9.9-darwin-arm64.tar.gz")
		})
		if got != "archive" {
			t.Errorf("%s: archive = %q", src, got)
		}
		if _, err := src.Open(context.Background(), "https://dl.snowremote.com/anyremote/missing.delta"); err == nil {
			t.Errorf("%s: a missing file opened", src)
		}
	}
}

func TestInstallAndRelaunchWaitsIdleBeforeInstall(t *testing.T) {
	origBusy := updateBusy
	origInstall := runInstallUpdate
	origRelaunch := runRelaunchApp
	origPoll := idlePollEvery
	t.Cleanup(func() {
		updateBusy = origBusy
		runInstallUpdate = origInstall
		runRelaunchApp = origRelaunch
		idlePollEvery = origPoll
	})

	idlePollEvery = 5 * time.Millisecond
	var busy atomic.Bool
	busy.Store(true)
	updateBusy = busy.Load

	var events []string
	var installed atomic.Bool
	runInstallUpdate = func(ctx context.Context, up *mygo.Update, progress func(done, total int64)) error {
		if busy.Load() {
			t.Errorf("Install called while app was still busy")
		}
		events = append(events, "install")
		installed.Store(true)
		return nil
	}
	runRelaunchApp = func(args ...string) {
		events = append(events, "relaunch")
	}

	done := make(chan error, 1)
	go func() {
		done <- installAndRelaunch(context.Background(), &mygo.Update{Version: "9.9.9"}, true)
	}()

	time.Sleep(25 * time.Millisecond)
	if installed.Load() {
		t.Fatal("Install should not run while busy")
	}
	busy.Store(false)

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("installAndRelaunch: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for installAndRelaunch")
	}
	if !slices.Equal(events, []string{"install", "relaunch"}) {
		t.Fatalf("events = %v, want [install relaunch]", events)
	}
}

func TestClearRunningOldFile(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "SnowRemote.exe")
	oldPath := filepath.Join(dir, ".SnowRemote.exe.old-4412")
	if err := os.WriteFile(oldPath, []byte("old-image"), 0o644); err != nil {
		t.Fatalf("write oldPath: %v", err)
	}

	clearRunningOldFile(exe, 4412)

	if _, err := os.Lstat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be moved aside, lstat err=%v", oldPath, err)
	}
	matches, err := filepath.Glob(filepath.Join(dir, ".*.old-*"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(matches) != 1 || !strings.HasPrefix(filepath.Base(matches[0]), ".SnowRemote.exe.old-4412-") {
		t.Fatalf("moved files = %v, want one .SnowRemote.exe.old-4412-* file", matches)
	}
}

func TestUpdateRowsUsePermissionSnapshot(t *testing.T) {
	oldOn, oldVisible := updatesOn.Swap(false), showUpdateControls.Load()
	t.Cleanup(func() {
		updatesOn.Store(oldOn)
		showUpdateControls.Store(oldVisible)
	})
	// Simulate a positive snapshot without a packaged updater. Rendering
	// must not recompute it, even when the live check would return false.
	showUpdateControls.Store(true)
	a := new(App)
	for range 10 {
		if len(a.updateRows()) == 0 {
			t.Fatal("render ignored the cached update permission")
		}
	}
	if refreshUpdateControls() || len(a.updateRows()) != 0 {
		t.Fatal("disabled updater still visible after refresh")
	}
}
