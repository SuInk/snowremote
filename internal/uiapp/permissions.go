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

	"anyremote/internal/permissionflow"
	"github.com/egoist/mygo"

	"anyremote/internal/platform"
)

// permState tracks live OS permission status and active guide flows without blocking UI.
type permState struct {
	helpOpen                   bool // UI thread only
	signature                  string
	checkingSignature          bool
	resetResult                string
	screenStatus, accessStatus permissionflow.Status
	screenFailed, accessFailed bool
	resetOpen                  bool
	resetTarget                permissionflow.Permission
	resetting                  bool
	mu                         sync.Mutex
	guidingScr                 bool
	guidingAcc                 bool
	promptedAcc                bool
	guideCancel                context.CancelFunc
	asked                      map[permissionflow.Permission]bool // sent to 系统设置 for it, in this run
}

// permAsked: the user was sent to grant p since SnowRemote opened.
func (a *App) permAsked(p permissionflow.Permission) bool {
	a.perms.mu.Lock()
	defer a.perms.mu.Unlock()
	return a.perms.asked[p]
}

func (ps *permState) checkLocalMacPermissions(localHostPerms func() (scr, acc bool)) (scrOK, accOK bool) {
	if runtime.GOOS != "darwin" {
		return true, true
	}
	stScr, err1 := permissionflow.Check(permissionflow.ScreenRecording)
	stAcc, err2 := permissionflow.Check(permissionflow.Accessibility)
	ps.screenStatus, ps.accessStatus = stScr, stAcc
	ps.screenFailed, ps.accessFailed = err1 != nil, err2 != nil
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
	a.triggerPermissionGuides(p)
}

// triggerMissingPermissionsGuide guides through every missing macOS permission in one flow.
// Accessibility goes first because macOS reports it Granted immediately without a restart, so the
// guide advances straight to Screen Recording and the user only restarts SnowRemote once at the end.
func (a *App) triggerMissingPermissionsGuide() {
	var perms []permissionflow.Permission
	if !a.permAccessOK {
		perms = append(perms, permissionflow.Accessibility)
	}
	if !a.permScreenOK {
		perms = append(perms, permissionflow.ScreenRecording)
	}
	a.triggerPermissionGuides(perms...)
}

// triggerPermissionGuides runs the macOS permission guides for perms in order, advancing to the next
// permission as soon as the previous one is granted.
func (a *App) triggerPermissionGuides(perms ...permissionflow.Permission) {
	if runtime.GOOS != "darwin" || len(perms) == 0 {
		return
	}
	setGuiding := func(p permissionflow.Permission, on bool) {
		a.perms.mu.Lock()
		if on {
			if a.perms.asked == nil {
				a.perms.asked = map[permissionflow.Permission]bool{}
			}
			a.perms.asked[p] = true
		}
		if p == permissionflow.ScreenRecording {
			a.perms.guidingScr = on
		} else if p == permissionflow.Accessibility {
			a.perms.guidingAcc = on
		}
		a.perms.mu.Unlock()
	}

	a.perms.mu.Lock()
	if a.perms.guideCancel != nil {
		a.perms.guideCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	a.perms.guideCancel = cancel
	a.perms.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			a.runUI(func() {
				a.perms.mu.Lock()
				a.perms.guidingScr = false
				a.perms.guidingAcc = false
				a.perms.mu.Unlock()
				a.refreshPermissionsUI()
			})
		}()

		for _, p := range perms {
			if ctx.Err() != nil {
				return
			}
			setGuiding(p, true)
			st, _ := permissionflow.Check(p)
			if st == permissionflow.Granted {
				setGuiding(p, false)
				a.runUI(a.refreshPermissionsUI)
				continue
			}
			// First try native OS prompt if undetermined, then open System Settings + floating drag card!
			_, _ = permissionflow.Request(ctx, p)
			if st2, _ := permissionflow.Check(p); st2 == permissionflow.Granted {
				setGuiding(p, false)
				a.runUI(a.refreshPermissionsUI)
				continue
			}
			st3, err := permissionflow.Guide(ctx, p, permissionflow.GuideOptions{})
			setGuiding(p, false)
			a.runUI(a.refreshPermissionsUI)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				// Keep the manual route available if the floating guide cannot start.
				if openErr := permissionflow.OpenSettings(p); openErr != nil {
					a.runUI(func() {
						a.pendingToast = fmt.Sprintf(tr("请手动打开「系统设置 › 隐私与安全性 › %s」"), p.Title())
					})
				}
				return
			}
			if st3 != permissionflow.Granted {
				return
			}
		}
	}()
}

const appBundleID = "com.snowremote.app"

// Only reset the service the user confirmed for this app.
func permissionResetArgs(p permissionflow.Permission) ([]string, error) {
	var service string
	switch p {
	case permissionflow.ScreenRecording:
		service = "ScreenCapture"
	case permissionflow.Accessibility:
		service = "Accessibility"
	default:
		return nil, fmt.Errorf("unsupported permission %q", p)
	}
	return []string{"reset", service, appBundleID}, nil
}

func (a *App) resetStaleTCCAndGuide(p permissionflow.Permission) {
	args, err := permissionResetArgs(p)
	if runtime.GOOS != "darwin" || err != nil || a.perms.resetting {
		return
	}
	a.perms.resetting = true
	a.perms.resetResult = ""
	go func() {
		code, err := permissionCommand("/usr/bin/tccutil", args...)
		a.runUI(func() {
			a.perms.resetting = false
			result := p.Title() + " · " + commandStatus("tccutil", code, err)
			if err != nil {
				a.perms.resetResult = result + " · " + tr("重置失败，请在系统设置中移除 SnowRemote 后重新添加。")
				a.pendingToast = a.perms.resetResult
				return
			}
			a.perms.resetResult = result + " · " + tr("已重置，请重新授权")
			a.pendingToast = a.perms.resetResult
			a.triggerPermissionGuide(p)
		})
	}()
}

// relaunchSelf cleanly exits the current PID first (avoiding listen port conflicts and duplicate Dock icons)
// and then launches SnowRemote.app fresh so macOS TCC applies newly granted Screen Recording permissions,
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

	// Detect if running inside .../SnowRemote.app/Contents/MacOS/SnowRemote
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
