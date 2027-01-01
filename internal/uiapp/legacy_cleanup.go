package uiapp

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const cleanupMarker = "legacy-cleanup-seen"

// A legacy profile indicates a migration, not proof that a second copy
// exists. Never advise removing the bundle we are currently running from.
func needsLegacyCleanup(exe, data, legacy string) bool {
	if exe == "" || legacy == "" {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(exe), "/") {
		if strings.EqualFold(part, "AnyRemote.app") || strings.EqualFold(part, "AnyRemote") {
			return false
		}
	}
	if _, err := os.Stat(filepath.Join(data, cleanupMarker)); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	st, err := os.Stat(legacy)
	return err == nil && st.IsDir()
}

func showLegacyCleanup() bool {
	if runtime.GOOS != "darwin" || !updatesOn.Load() || !mygo.App.IsPackaged() || mygo.IsDev() {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(exe)
	if err != nil || !needsLegacyCleanup(real, updateDataDir(), legacyUpdateDataDir()) {
		return false
	}
	// A migrated profile alone is normal. Prompt only for a separate app
	// in an installation folder, never a backup, alias or trashed copy.
	home, _ := os.UserHomeDir()
	dirs := []string{"/Applications"}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, "Applications"))
	}
	return hasSeparateLegacyApp(real, dirs...)
}

func hasSeparateLegacyApp(exe string, dirs ...string) bool {
	parent, ok := strings.CutSuffix(exe, "/SnowRemote.app/Contents/MacOS/SnowRemote")
	if !ok || !slices.Contains(dirs, parent) {
		return false
	}
	for _, dir := range dirs {
		old := filepath.Join(dir, "AnyRemote.app")
		// An in-place update can leave SnowRemote under the old bundle name.
		// Only a separate copy of the original app warrants a reminder.
		binary := filepath.Join(old, "Contents", "MacOS", "AnyRemote")
		if real, err := filepath.EvalSymlinks(binary); err != nil || real != binary {
			continue
		}
		if st, err := os.Stat(binary); err != nil || !st.Mode().IsRegular() || st.Mode()&0111 == 0 {
			continue
		}
		plist := filepath.Join(old, "Contents", "Info.plist")
		id, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleIdentifier", "raw", "-o", "-", plist).Output()
		if err == nil && strings.TrimSpace(string(id)) == "dev.anyremote.app" {
			return true
		}
	}
	return false
}

func (a *App) renderLegacyCleanup(c *ui.Context) {
	if !a.legacyCleanupChecked {
		a.legacyCleanupChecked = true
		// Another window may have dismissed the reminder since startup.
		if a.unlockPreviewHost != "" || a.unlockInProgress || !showLegacyCleanup() {
			a.legacyCleanup = false
			return
		}
	}
	macDialog(c, &a.legacyCleanup, tr("升级后请检查旧版 AnyRemote"), tr("单独安装 SnowRemote 不会自动卸载 AnyRemote。请先用 SnowRemote 确认设备和连接正常。如果仍有独立安装的旧版，请退出并卸载旧版 AnyRemote。请保留 SnowRemote 和应用数据。"), func() {
		if macButton(c.Key("legacy-cleanup-ok"), tr("知道了"), true).Clicked() {
			a.legacyCleanup = false
		}
	})
	if !a.legacyCleanup {
		_ = os.MkdirAll(updateDataDir(), 0o700)
		_ = os.WriteFile(updatePath(cleanupMarker), []byte("1"), 0o600)
	}
}
