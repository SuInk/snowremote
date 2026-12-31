//go:build darwin && !ios

package uiapp

import (
	"errors"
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

func planBundleRename(exe, home string) *bundleRename {
	parent, ok := strings.CutSuffix(exe, "/AnyRemote.app/Contents/MacOS/SnowRemote")
	if !ok || (parent != "/Applications" && (home == "" || parent != filepath.Join(home, "Applications"))) {
		return nil
	}
	old := filepath.Join(parent, "AnyRemote.app")
	real, err := filepath.EvalSymlinks(exe)
	if err != nil || real != exe {
		return nil
	}
	info, err := os.Lstat(old)
	if err != nil || !info.IsDir() {
		return nil
	}
	return &bundleRename{old: old, new: filepath.Join(parent, "SnowRemote.app"), original: info}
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
		return nil
	}
	// A manual update may already have a helper waiting for this path on exit.
	updater.OnInstalled(func() { r.blocked.Store(true) })
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { r.blocked.Store(true) })
	return func() {
		if err := r.whenIdle(r.renameAndRestart); err != nil {
			log.Printf("updates: keeping the current app path: %v", err)
		}
	}
}

func (r *bundleRename) whenIdle(rename func() error) error {
	if _, err := os.Lstat(r.new); !errors.Is(err, os.ErrNotExist) {
		return errors.New("SnowRemote.app already exists or cannot be checked")
	}
	id, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleIdentifier", "raw", "-o", "-", filepath.Join(r.old, "Contents/Info.plist")).Output()
	if err != nil || strings.TrimSpace(string(id)) != "com.snowremote.app" {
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
