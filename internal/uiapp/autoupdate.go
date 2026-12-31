package uiapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"tailscale.com/atomicfile"

	"anyremote/internal/auth"
)

// Automatic updates: the app checks 5 seconds
// after launch and then every 30 minutes, on the channel the user chose
// (正式版, the latest GitHub release, or 测试版, the canary release that
// make release-canary publishes after every merge). A newer version is
// downloaded and swapped in in the background, and the app relaunches into
// it once nobody is controlling this Mac and it isn't showing another
// computer. Before swapping, it keeps a copy of the running bundle: if the
// new version doesn't come up healthy, a watchdog put back the copy and
// opens it, and a version that failed 3 times is no longer installed.
//
// With 自动安装 off, the update window of the updater plugin offers updates
// as before.

const (
	firstAutoCheck  = 5 * time.Second
	autoCheckEvery  = 30 * time.Minute
	idlePoll        = 30 * time.Second
	healthyAfter    = 30 * time.Second
	watchdogWait    = 150 // seconds: a relaunched version not healthy by then is rolled back
	maxInstallTries = 3
)

const (
	channelStable = "stable"
	channelCanary = "canary"
)

// updatePrefs is update-prefs.json in the app's user data directory.
type updatePrefs struct {
	Channel string `json:"channel,omitempty"` // channelStable ("") or channelCanary
	// ManualInstall: offer updates in the update window instead of installing them.
	ManualInstall bool `json:"manual_install,omitempty"`
}

// pendingUpdate is update-pending.json: an update installed and relaunched
// into, not yet found healthy.
type pendingUpdate struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Bundle string `json:"bundle"`
	Backup string `json:"backup"`
}

var (
	updMu    sync.Mutex
	updPrefs updatePrefs
	// updateBusy reports whether the app is in use for remote control (set by New).
	updateBusy  func() bool
	autoRunning sync.Mutex // one automatic install at a time

	// Hooks for tests.
	runInstallUpdate = func(ctx context.Context, up *mygo.Update, progress func(done, total int64)) error {
		return up.Install(ctx, progress)
	}
	runRelaunchApp = func(args ...string) {
		mygo.App.Relaunch(args...)
	}
	idlePollEvery = idlePoll
)

func updateDataDir() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil || dir == "" {
		dir = filepath.Join(os.TempDir(), "SnowRemote")
	}
	return dir
}

func updatePath(name string) string { return filepath.Join(updateDataDir(), name) }

// legacyUpdateDataDir returns the old "AnyRemote" sibling of updateDataDir() so an auto-update
// launched from AnyRemote <= 0.2.23 (whose watchdog waits for AnyRemote/update-healthy-<version>)
// is confirmed by SnowRemote instead of being killed and rolled back after 150s.
func legacyUpdateDataDir() string {
	dir := updateDataDir()
	if filepath.Base(dir) != "SnowRemote" {
		return ""
	}
	return filepath.Join(filepath.Dir(dir), "AnyRemote")
}

func loadUpdatePrefs() {
	var p updatePrefs
	if b, err := os.ReadFile(updatePath("update-prefs.json")); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	updMu.Lock()
	updPrefs = p
	updMu.Unlock()
	mygo.Updater.SetPrereleases(p.Channel == channelCanary)
}

func currentUpdatePrefs() updatePrefs {
	updMu.Lock()
	defer updMu.Unlock()
	return updPrefs
}

func setUpdatePrefs(fn func(*updatePrefs)) {
	updMu.Lock()
	fn(&updPrefs)
	p := updPrefs
	updMu.Unlock()
	mygo.Updater.SetPrereleases(p.Channel == channelCanary)
	// Keep our own background check loop in charge of update reminders (always on) so the
	// updater plugin does not pop up its own modal behind our back; the sidebar badge opens it.
	updater.SetAutomaticChecks(false)
	if b, err := json.MarshalIndent(p, "", "  "); err == nil {
		_ = os.MkdirAll(updateDataDir(), 0o755)
		if err := os.WriteFile(updatePath("update-prefs.json"), b, 0o644); err != nil {
			log.Printf("updates: saving the update settings: %v", err)
		}
	}
	go autoUpdateOnce()
}

// failedTries is how many times version was rolled back (update-failed.log,
// written by the watchdog, one line a rollback).
func failedTries(version string) int {
	b, _ := os.ReadFile(updatePath("update-failed.log"))
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == version {
			n++
		}
	}
	return n
}

// startAutoUpdates runs when the app is ready: it confirms an update the
// app relaunched into, then checks on its schedule.
func startAutoUpdates() {
	afterHealthy := prepareBundleRename()
	go func() {
		if !confirmHealthy() {
			return
		}
		// Not before: the version put back otherwise couldn't read the key there.
		if err := auth.MoveKeyToKeychain(); err != nil {
			log.Printf("updates: the device key stays in its file: %v", err)
		}
		if afterHealthy != nil {
			afterHealthy()
		}
	}()
	// Always check on our own schedule so update reminders cannot be disabled; only automatic
	// background installation is governed by ManualInstall.
	updater.SetAutomaticChecks(false)
	go func() {
		time.Sleep(firstAutoCheck)
		for {
			autoUpdateOnce()
			time.Sleep(autoCheckEvery)
		}
	}()
}

// confirmHealthy marks the update the app relaunched into as good once the
// app has run a while, so that the watchdog leaves it, and drops the copy
// of the old version. It reports whether this version is here to stay: once it has run that while.
func confirmHealthy() bool {
	pendingDir := updateDataDir()
	b, err := os.ReadFile(filepath.Join(pendingDir, "update-pending.json"))
	if err != nil {
		if legacy := legacyUpdateDataDir(); legacy != "" {
			if lb, lerr := os.ReadFile(filepath.Join(legacy, "update-pending.json")); lerr == nil {
				pendingDir, b, err = legacy, lb, nil
			}
		}
	}
	if err != nil {
		time.Sleep(healthyAfter)
		return true // no update under way
	}
	pendingFile := filepath.Join(pendingDir, "update-pending.json")
	var p pendingUpdate
	if json.Unmarshal(b, &p) != nil {
		os.Remove(pendingFile)
		return false
	}
	if p.To != shownVersion() {
		// Rolled back, or started from elsewhere.
		log.Printf("updates: running %s, not the update %s", shownVersion(), p.To)
		os.Remove(pendingFile)
		return false
	}
	time.Sleep(healthyAfter)
	if err := os.WriteFile(filepath.Join(pendingDir, "update-healthy-"+p.To), []byte(time.Now().Format(time.RFC3339)), 0o644); err != nil {
		log.Printf("updates: %v", err)
		return false
	}
	log.Printf("updates: %s runs well, keeping it", p.To)
	os.Remove(pendingFile)
	if p.Backup != "" {
		os.RemoveAll(p.Backup)
	}
	return true
}

func healthyMarker(version string) string { return updatePath("update-healthy-" + version) }

// autoUpdateOnce checks for a newer version (always updating the sidebar reminder), and when
// automatic install is enabled, installs and relaunches into it once the app is idle.
func autoUpdateOnce() {
	if !updatesOn.Load() || !mygo.Updater.Enabled() {
		return
	}
	if !autoRunning.TryLock() {
		return
	}
	defer autoRunning.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	up, err := checkForUpdate(ctx)
	cancel()
	if err != nil {
		log.Printf("updates: %v", err)
		return
	}
	if up == nil || currentUpdatePrefs().ManualInstall {
		return
	}
	if n := failedTries(up.Version); n >= maxInstallTries {
		log.Printf("updates: not installing %s, which failed %d times", up.Version, n)
		return
	}
	waited := false
	for updateBusy != nil && updateBusy() {
		if currentUpdatePrefs().ManualInstall {
			return
		}
		waited = true
		time.Sleep(idlePollEvery)
	}
	if waited {
		// Re-check after waiting so we install the newest release rather than a stale one.
		if currentUpdatePrefs().ManualInstall {
			return
		}
		rctx, rcancel := context.WithTimeout(context.Background(), 30*time.Minute)
		latest, err := checkForUpdate(rctx)
		rcancel()
		if err != nil {
			log.Printf("updates: %v", err)
			return
		}
		if latest == nil {
			return
		}
		up = latest
		if n := failedTries(up.Version); n >= maxInstallTries {
			log.Printf("updates: not installing %s, which failed %d times", up.Version, n)
			return
		}
	}
	autoInstall(up, time.Now())
}

// autoRunning serializes automatic installs. Count starts, not just watchdog
// rollbacks: an interrupted download, a failed swap, or a relaunch into the
// old binary can otherwise fetch the same archive on every check.
func autoInstall(up *mygo.Update, now time.Time) {
	if currentUpdatePrefs().ManualInstall || !autoAttempts.reserve(up.Version, now) {
		return
	}
	if err := installAndRelaunch(context.Background(), up, true); err != nil {
		log.Printf("updates: installing %s: %v", up.Version, err)
	}
}

type updateAttempt struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

type updateAttempts []updateAttempt

var autoAttempts updateAttempts

// Keep checking the manifest and allow manual updates. Limit each target
// version to three automatic attempts in a rolling day, at least an hour apart.
func (a *updateAttempts) reserve(version string, now time.Time) bool {
	path := updatePath("update-attempts.json")
	if *a == nil {
		if b, err := os.ReadFile(path); err == nil {
			if json.Unmarshal(b, a) != nil {
				*a = nil
			}
		}
	}
	*a = slices.DeleteFunc(*a, func(attempt updateAttempt) bool {
		age := now.Sub(attempt.At)
		return age < 0 || age >= 24*time.Hour
	})
	count := 0
	for _, attempt := range *a {
		if attempt.Version == version {
			count++
			if now.Sub(attempt.At) < time.Hour || count >= maxInstallTries {
				return false
			}
		}
	}
	*a = append(*a, updateAttempt{Version: version, At: now})
	// Persist before Install can restart the process. If storage is unavailable,
	// the in-memory limit still applies to all subsequent checks in this run.
	b, err := json.Marshal(*a)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o755)
	}
	if err == nil {
		err = atomicfile.WriteFile(path, b, 0o600)
	}
	if err != nil {
		log.Printf("updates: saving automatic install attempts: %v", err)
	}
	return true
}

// clearRunningOldFile moves aside an existing .<exe>.old-<pid> left by an earlier install of this
// same process (for example, after a manual install followed by "Relaunch Later"). On Windows,
// mygo's swapFiles always renames the current executable to .<exe>.old-<pid>; if that target is
// already this running process's image, a second Install fails with Access is denied. Renaming the
// locked file to a unique .old-<pid>-<ts> suffix frees the target and still matches mygo's
// .*.old-* startup cleanup glob.
func clearRunningOldFile(exe string, pid int) {
	if exe == "" || pid <= 0 {
		return
	}
	oldPath := filepath.Join(filepath.Dir(exe), fmt.Sprintf(".%s.old-%d", filepath.Base(exe), pid))
	if _, err := os.Lstat(oldPath); err != nil {
		return
	}
	moved := fmt.Sprintf("%s-%d", oldPath, time.Now().UnixNano())
	if err := os.Rename(oldPath, moved); err != nil {
		log.Printf("updates: moving aside %s: %v", oldPath, err)
	}
}

// installAndRelaunch waits until the app is idle (when waitIdle), keeps a copy of the running
// bundle, installs up and immediately relaunches into it under the watchdog. Waiting before
// Install ensures we never leave the executable renamed to .<exe>.old-<pid> while waiting to
// restart.
func installAndRelaunch(ctx context.Context, up *mygo.Update, waitIdle bool) error {
	if waitIdle {
		for updateBusy != nil && updateBusy() {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(idlePollEvery):
			}
		}
	}
	if runtime.GOOS == "windows" {
		if exe, err := os.Executable(); err == nil {
			clearRunningOldFile(exe, os.Getpid())
		}
	}
	from := shownVersion()
	bundle := runningBundle()
	backup := ""
	if bundle != "" {
		backup = updatePath("update-rollback/" + filepath.Base(bundle))
		os.RemoveAll(filepath.Dir(backup))
		if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
			return err
		}
		// A clone on APFS: instant, and no space until the files differ.
		if out, err := exec.Command("/bin/cp", "-Rc", bundle, backup).CombinedOutput(); err != nil {
			return errors.New("copying the running version: " + strings.TrimSpace(string(out)))
		}
	}
	log.Printf("updates: installing %s over %s", up.Version, from)
	last := time.Now()
	ictx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	err := runInstallUpdate(ictx, up, func(done, total int64) {
		if time.Since(last) > 5*time.Second || done == total {
			last = time.Now()
			log.Printf("updates: downloaded %d of %d bytes", done, total)
		}
	})
	if err != nil {
		if backup != "" {
			os.RemoveAll(filepath.Dir(backup))
		}
		return err
	}
	os.Remove(healthyMarker(up.Version))
	if bundle != "" {
		p := pendingUpdate{From: from, To: up.Version, Bundle: bundle, Backup: backup}
		b, _ := json.Marshal(p)
		if err := os.WriteFile(updatePath("update-pending.json"), b, 0o644); err != nil {
			return err
		}
		if err := startWatchdog(p); err != nil {
			log.Printf("updates: no rollback for %s: %v", up.Version, err)
		}
	}
	log.Printf("updates: relaunching into %s", up.Version)
	runRelaunchApp(reopenArgs(from)...)
	return nil
}

func reopenArgs(from string) []string {
	args := relaunchArgs(os.Args[1:], from)
	if windowHidden.Load() {
		args = append(args, "-hidden") // an update doesn't bring the window back up
	}
	return args
}

// runningBundle is the .app the app runs from, "" when it isn't one.
func runningBundle() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return ""
	}
	i := strings.Index(exe, ".app/Contents/MacOS/")
	if i < 0 {
		return ""
	}
	return exe[:i+len(".app")]
}

// watchdogScript waits for the relaunched version to be marked healthy and
// otherwise puts the old one back and opens it.
const watchdogScript = `
bundle="$1" backup="$2" healthy="$3" to="$4" faillog="$5" wait="$6"
sleep "$wait"
[ -e "$healthy" ] && exit 0
[ -d "$backup" ] || exit 0
echo "watchdog: $to did not come up, rolling back" >&2
pkill -f "$bundle/Contents/MacOS/" 2>/dev/null
sleep 3
pkill -9 -f "$bundle/Contents/MacOS/" 2>/dev/null
rm -rf "$bundle.broken"
mv "$bundle" "$bundle.broken" && mv "$backup" "$bundle" && rm -rf "$bundle.broken"
echo "$to" >>"$faillog"
open "$bundle"
`

// viewerProcessRunning reports whether a viewer (viewer.go) of this app runs.
func viewerProcessRunning() bool {
	bundle := runningBundle()
	if bundle == "" {
		return false
	}
	return exec.Command("/usr/bin/pgrep", "-f", bundle+"/Contents/MacOS/.* -viewer").Run() == nil
}
