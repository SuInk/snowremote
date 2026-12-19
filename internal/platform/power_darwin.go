//go:build darwin && !ios

package platform

import (
	"errors"
	"sync"

	"github.com/ebitengine/purego"

	"anyremote/internal/protocol"
)

var (
	lockOnce sync.Once
	lockFn   func() int32
)

func (p *darwinProvider) PowerActions() []string {
	return []string{protocol.PowerLock, protocol.PowerDisplaySleep, protocol.PowerSleep,
		protocol.PowerRestart, protocol.PowerShutdown, protocol.PowerLogout}
}

// loginwindowEvent asks loginwindow to restart, shut down or log out without its own dialog, as
// the Apple menu's items do once confirmed; an app with unsaved work can still hold it up.
func loginwindowEvent(code string) error {
	return runPower("/usr/bin/osascript", "-e", `tell application "loginwindow" to «event aevt`+code+`»`)
}

func (p *darwinProvider) Power(action string) error {
	switch action {
	case protocol.PowerLock:
		lockOnce.Do(func() {
			if _, err := purego.Dlsym(p.lib, "ar_lock_screen"); err == nil {
				purego.RegisterLibFunc(&lockFn, p.lib, "ar_lock_screen")
			}
		})
		if lockFn != nil && lockFn() == 0 {
			return nil
		}
		// No lock call: turning the screens off locks when a password is asked for at once.
		return runPower("/usr/bin/pmset", "displaysleepnow")
	case protocol.PowerDisplaySleep:
		return runPower("/usr/bin/pmset", "displaysleepnow")
	case protocol.PowerSleep:
		return runPower("/usr/bin/pmset", "sleepnow")
	case protocol.PowerRestart:
		return loginwindowEvent("rrst")
	case protocol.PowerShutdown:
		return loginwindowEvent("rsdn")
	case protocol.PowerLogout:
		return loginwindowEvent("rlgo")
	}
	return errors.New("unknown power action " + action)
}
