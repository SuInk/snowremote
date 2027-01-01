//go:build darwin && !ios

package uiapp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"golang.org/x/sys/unix"
)

// An old updater installs the new bundle under the old file name. Only
// migrate our own running installation, never a backup, disk image, custom
// name, or a bundle selected by a path in update-pending.json.
type bundleRename struct {
	old, new string
	original os.FileInfo
	blocked  atomic.Bool // another update staged, or shutdown already in progress
}

const lsregisterPath = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"

type registrationCommand func(string, ...string) error

func runRegistrationTool(tool string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, tool, args...).Run()
}

func installedBundle(exe, home, name string) (string, os.FileInfo) {
	parent, ok := strings.CutSuffix(exe, "/"+name+"/Contents/MacOS/SnowRemote")
	if !ok || (parent != "/Applications" && (home == "" || parent != filepath.Join(home, "Applications"))) {
		return "", nil
	}
	real, err := filepath.EvalSymlinks(exe)
	if err != nil || real != exe {
		return "", nil
	}
	path := filepath.Join(parent, name)
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return "", nil
	}
	return path, info
}

func planBundleRename(exe, home string) *bundleRename {
	old, info := installedBundle(exe, home, "AnyRemote.app")
	if info == nil {
		return nil
	}
	return &bundleRename{old: old, new: filepath.Join(filepath.Dir(old), "SnowRemote.app"), original: info}
}

func isSnowRemoteBundle(path string) bool {
	id, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleIdentifier", "raw", "-o", "-", filepath.Join(path, "Contents/Info.plist")).Output()
	return err == nil && strings.TrimSpace(string(id)) == "com.snowremote.app"
}

// Also repair already-renamed installs. Run after health confirmation in the
// new process, never from a quit callback that might still be canceled.
func refreshInstalledBundle(path string, original os.FileInfo, marker string, run registrationCommand) error {
	var stat unix.Stat_t
	if err := unix.Lstat(path, &stat); err != nil {
		return err
	}
	stamp := fmt.Sprintf("%s:%d:%d:%d", path, stat.Dev, stat.Ino, original.ModTime().UnixNano())
	if b, err := os.ReadFile(marker); err == nil && string(b) == stamp {
		return nil
	}
	if !sameBundle(path, original) || !isSnowRemoteBundle(path) {
		return errors.New("unexpected installed app")
	}
	if err := run(lsregisterPath, "-f", path); err != nil {
		return fmt.Errorf("register SnowRemote: %w", err)
	}
	if !sameBundle(path, original) {
		return errors.New("app replaced during registration")
	}
	if err := run("/usr/bin/mdimport", "-i", path); err != nil {
		return fmt.Errorf("request Spotlight import: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(marker), 0700); err != nil {
		return err
	}
	return os.WriteFile(marker, []byte(stamp), 0600)
}

func sameBundle(path string, original os.FileInfo) bool {
	info, err := os.Lstat(path)
	return err == nil && os.SameFile(original, info)
}

// lsregister -u needs the bundle to still exist. Never unregister a
// different copy or block an upgrade if Launch Services is unavailable.
func (r *bundleRename) migrate(run registrationCommand, rename func() error) error {
	if !sameBundle(r.old, r.original) {
		return errors.New("installation replaced before unregister")
	}
	if err := run(lsregisterPath, "-u", r.old); err != nil {
		log.Printf("updates: unregister old app: %v", err)
	}
	// A remote session may have started while lsregister was running.
	if r.blocked.Load() || (updateBusy != nil && updateBusy()) {
		r.restoreRegistration(run)
		return nil
	}
	err := rename()
	r.restoreRegistration(run)
	return err
}

// A successful move leaves no original bundle at the old path.
func (r *bundleRename) restoreRegistration(run registrationCommand) {
	if sameBundle(r.old, r.original) {
		if e := run(lsregisterPath, "-f", r.old); e != nil {
			log.Printf("updates: restore app registration: %v", e)
		}
	}
}

// Rename the signed bundle intact. RENAME_EXCL also protects an empty
// destination directory or a symlink created between our check and rename.
func (r *bundleRename) move(from, to string) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if !os.SameFile(r.original, info) {
		return errors.New("the installed app changed before the rename")
	}
	return unix.RenamexNp(from, to, unix.RENAME_EXCL)
}

func prepareBundleRename() func() {
	exe, err := os.Executable()
	if err != nil || !mygo.App.IsPackaged() || mygo.IsDev() {
		return nil
	}
	home, _ := os.UserHomeDir()
	r := planBundleRename(exe, home)
	if r == nil {
		path, info := installedBundle(exe, home, "SnowRemote.app")
		if info == nil {
			return nil
		}
		return func() {
			if err := refreshInstalledBundle(path, info, updatePath("mac-app-registration-v1"), runRegistrationTool); err != nil {
				log.Printf("updates: retry app registration on next launch: %v", err)
			}
		}
	}
	// A manual update may already have a helper waiting for this path on exit.
	updater.OnInstalled(func() { r.blocked.Store(true) })
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { r.blocked.Store(true) })
	return func() {
		if err := r.whenIdle(func() error { return r.migrate(runRegistrationTool, r.renameAndRestart) }); err != nil {
			log.Printf("updates: keeping the current app path: %v", err)
		}
	}
}

func (r *bundleRename) whenIdle(rename func() error) error {
	if _, err := os.Lstat(r.new); !errors.Is(err, os.ErrNotExist) {
		return errors.New("SnowRemote.app already exists or cannot be checked")
	}
	if !isSnowRemoteBundle(r.old) {
		return errors.New("unexpected app identifier")
	}
	for !r.blocked.Load() {
		if (updateBusy == nil || !updateBusy()) && autoRunning.TryLock() {
			defer autoRunning.Unlock()
			// An automatic install may now be waiting for the old path on exit.
			if _, err := os.Lstat(updatePath("update-pending.json")); !errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return rename()
		}
		time.Sleep(idlePollEvery)
	}
	return nil
}

func (r *bundleRename) renameAndRestart() error {
	var moveErr error
	mygo.RunOnMain(func() {
		if r.blocked.Load() {
			return
		}
		if moveErr = r.move(r.old, r.new); moveErr != nil {
			return
		}
		// MyGo remembers the executable path at process startup. Open the new
		// path explicitly, so future updates don't target the old name again.
		args := reopenArgs("")
		off := mygo.App.OnQuit(func() { r.reopen(args) })
		var undo func()
		undo = mygo.App.OnQuitCanceled(func() {
			undo()
			off()
			if err := r.move(r.new, r.old); err != nil {
				log.Printf("updates: restoring the app name after canceled quit: %v", err)
			} else {
				go r.restoreRegistration(runRegistrationTool)
			}
		})
		mygo.App.Quit()
	})
	return moveErr
}

func (r *bundleRename) reopen(args []string) {
	info, err := os.Lstat(r.new)
	if err != nil || !os.SameFile(r.original, info) {
		log.Print("updates: the renamed app changed before relaunch")
		return
	}
	open := []string{"-n"}
	if windowHidden.Load() {
		open = append(open, "-g")
	}
	open = append(open, r.new)
	if len(args) > 0 {
		open = append(open, "--args")
		open = append(open, args...)
	}
	if err := exec.Command("/usr/bin/open", open...).Run(); err != nil {
		// Keep an unattended host reachable if Launch Services is unavailable.
		log.Printf("updates: reopening the renamed app directly: %v", err)
		cmd := exec.Command(filepath.Join(r.new, "Contents/MacOS/SnowRemote"), args...)
		if err := cmd.Start(); err != nil {
			log.Printf("updates: starting the renamed app: %v", err)
			return
		}
		_ = cmd.Process.Release()
	}
}
