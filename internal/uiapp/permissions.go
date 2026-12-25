package uiapp

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"

	"anyremote/internal/platform"
)

// permState tracks live OS permission status and active guide flows without blocking UI.
type permState struct {
	mu          sync.Mutex
	guidingScr  bool
	guidingAcc  bool
	promptedAcc bool
	guideCancel context.CancelFunc
	asked       map[permissionflow.Permission]bool // sent to 系统设置 for it, in this run
}

// permAsked: the user was sent to grant p since AnyRemote opened.
func (a *App) permAsked(p permissionflow.Permission) bool {
	a.perms.mu.Lock()
	defer a.perms.mu.Unlock()
	return a.perms.asked[p]
}

func checkLocalMacPermissions(localHostPerms func() (scr, acc bool)) (scrOK, accOK bool) {
	if runtime.GOOS != "darwin" {
		return true, true
	}
	stScr, err1 := permissionflow.Check(permissionflow.ScreenRecording)
	stAcc, err2 := permissionflow.Check(permissionflow.Accessibility)
	scrOK = err1 == nil && stScr == permissionflow.Granted
	accOK = err2 == nil && stAcc == permissionflow.Granted

	if localHostPerms != nil {
		hScr, hAcc := localHostPerms()
		scrOK = scrOK || hScr
		accOK = accOK || hAcc
	}
	return scrOK, accOK
}

func screenRecordingTitle() string {
	if runtime.GOOS == "darwin" {
		if t := permissionflow.ScreenRecording.Title(); t != "" {
			return t
		}
	}
	return tr("屏幕录制")
}

func accessibilityTitle() string {
	if runtime.GOOS == "darwin" {
		if t := permissionflow.Accessibility.Title(); t != "" {
			return t
		}
	}
	return tr("辅助功能控制")
}

// triggerPermissionGuide launches the native macOS request/System Settings guide + floating drag card.
func (a *App) triggerPermissionGuide(p permissionflow.Permission) {
	if runtime.GOOS != "darwin" {
		return
	}
	a.perms.mu.Lock()
	if a.perms.guideCancel != nil {
		a.perms.guideCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	a.perms.guideCancel = cancel
	if a.perms.asked == nil {
		a.perms.asked = map[permissionflow.Permission]bool{}
	}
	a.perms.asked[p] = true
	if p == permissionflow.ScreenRecording {
		a.perms.guidingScr = true
	} else if p == permissionflow.Accessibility {
		a.perms.guidingAcc = true
	}
	a.perms.mu.Unlock()

	go func() {
		defer func() {
			a.runUI(func() {
				a.perms.mu.Lock()
				if p == permissionflow.ScreenRecording {
					a.perms.guidingScr = false
				} else if p == permissionflow.Accessibility {
					a.perms.guidingAcc = false
				}
				a.perms.mu.Unlock()
				a.refreshPermissionsUI()
			})
		}()

		st, _ := permissionflow.Check(p)
		if st == permissionflow.Granted {
			return
		}
		// First try native OS prompt if undetermined, then open System Settings + floating drag card!
		_, _ = permissionflow.Request(ctx, p)
		if st2, _ := permissionflow.Check(p); st2 == permissionflow.Granted {
			return
		}
		_, _ = permissionflow.Guide(ctx, p, permissionflow.GuideOptions{})
	}()
}

const appBundleID = "dev.anyremote.app"

// resetStaleTCCAndGuide clears stale ad-hoc CDHash entries in macOS TCC.db (which cause System Settings
// switches to appear ON while still denying a newly compiled build) and triggers a clean authorization guide.
func (a *App) resetStaleTCCAndGuide(p permissionflow.Permission) {
	if runtime.GOOS != "darwin" {
		return
	}
	go func() {
		switch p {
		case permissionflow.ScreenRecording:
			_ = exec.Command("tccutil", "reset", "ScreenCapture", appBundleID).Run()
		case permissionflow.Accessibility:
			_ = exec.Command("tccutil", "reset", "Accessibility", appBundleID).Run()
		default:
			_ = exec.Command("tccutil", "reset", "ScreenCapture", appBundleID).Run()
			_ = exec.Command("tccutil", "reset", "Accessibility", appBundleID).Run()
		}
		a.runUI(func() {
			a.triggerPermissionGuide(p)
		})
	}()
}

// relaunchSelf cleanly exits the current PID first (avoiding port :7890 conflicts and duplicate Dock icons)
// and then launches AnyRemote.app fresh so macOS TCC applies newly granted Screen Recording permissions,
// optionally reopening targetWindowID immediately!
func (a *App) relaunchSelf(targetWindowID uint32) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	var extraArgs []string
	if targetWindowID > 0 {
		extraArgs = append(extraArgs, fmt.Sprintf("-auto-window=%d", targetWindowID))
	}

	pidStr := fmt.Sprintf("%d", os.Getpid())

	// Detect if running inside .../AnyRemote.app/Contents/MacOS/AnyRemote
	if idx := strings.Index(exe, ".app/Contents/MacOS/"); idx > 0 {
		appBundle := filepath.Clean(exe[:idx+4])
		shArgs := []string{
			"-c",
			`pid="$1"; app="$2"; shift 2; while kill -0 "$pid" 2>/dev/null; do sleep 0.06; done; exec open "$app" "$@"`,
			"anyremote-relaunch",
			pidStr,
			appBundle,
		}
		if len(extraArgs) > 0 {
			shArgs = append(shArgs, "--args")
			shArgs = append(shArgs, extraArgs...)
		}
		a.cleanup()
		_ = exec.Command("/bin/sh", shArgs...).Start()
		mygo.App.Quit()
		go func() {
			platform.SettleDisplays()
			time.Sleep(180 * time.Millisecond)
			os.Exit(0)
		}()
		return
	}

	shArgs := []string{
		"-c",
		`pid="$1"; bin="$2"; shift 2; while kill -0 "$pid" 2>/dev/null; do sleep 0.06; done; exec "$bin" "$@"`,
		"anyremote-relaunch",
		pidStr,
		exe,
	}
	shArgs = append(shArgs, extraArgs...)
	a.cleanup()
	_ = exec.Command("/bin/sh", shArgs...).Start()
	mygo.App.Quit()
	go func() {
		platform.SettleDisplays()
		time.Sleep(180 * time.Millisecond)
		os.Exit(0)
	}()
}
