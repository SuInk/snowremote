//go:build darwin && !ios

package uiapp

import (
	"os"
	"path/filepath"
	"sync"

	"github.com/ebitengine/purego"
)

// libanyremote_uu.dylib (mac/uubridge): a UU Remote account, and AnyRemote computers reached
// through UU's port mapping. Missing (a plain `go run`), UU Remote is simply not offered.
type uuLib struct {
	start    func()
	version  func() int64
	status   func() string
	sendCode func(mobile string)
	loginSMS func(mobile, code string)
	startQR  func()
	logout   func()
	refresh  func()
}

var (
	uuOnce sync.Once
	uuL    *uuLib
	uuMu   sync.Mutex // ar_uu_status's string lasts until the next call
)

func loadUU() *uuLib {
	uuOnce.Do(func() {
		exe, err := os.Executable()
		if err != nil {
			return
		}
		dir := filepath.Dir(exe)
		for _, p := range []string{
			filepath.Join(dir, "libanyremote_uu.dylib"),
			filepath.Join(dir, "..", "Resources", "libanyremote_uu.dylib"),
			filepath.Join(dir, "..", "Resources", "darwin", "libanyremote_uu.dylib"),
		} {
			if _, err := os.Stat(p); err != nil {
				continue
			}
			h, err := purego.Dlopen(p, purego.RTLD_NOW|purego.RTLD_LOCAL)
			if err != nil {
				continue
			}
			l := &uuLib{}
			purego.RegisterLibFunc(&l.start, h, "ar_uu_start")
			purego.RegisterLibFunc(&l.version, h, "ar_uu_version")
			purego.RegisterLibFunc(&l.status, h, "ar_uu_status")
			purego.RegisterLibFunc(&l.sendCode, h, "ar_uu_send_code")
			purego.RegisterLibFunc(&l.loginSMS, h, "ar_uu_login_sms")
			purego.RegisterLibFunc(&l.startQR, h, "ar_uu_start_qr")
			purego.RegisterLibFunc(&l.logout, h, "ar_uu_logout")
			purego.RegisterLibFunc(&l.refresh, h, "ar_uu_refresh")
			uuL = l
			return
		}
	})
	return uuL
}

func uuAvailable() bool { return loadUU() != nil }

func uuStart() {
	if l := loadUU(); l != nil {
		l.start()
	}
}

func uuVersion() int64 {
	if l := loadUU(); l != nil {
		return l.version()
	}
	return 0
}

func uuStatusJSON() string {
	l := loadUU()
	if l == nil {
		return ""
	}
	uuMu.Lock()
	defer uuMu.Unlock()
	return l.status()
}

func uuSendCode(mobile string) {
	if l := loadUU(); l != nil {
		l.sendCode(mobile)
	}
}

func uuLoginSMS(mobile, code string) {
	if l := loadUU(); l != nil {
		l.loginSMS(mobile, code)
	}
}

func uuStartQR() {
	if l := loadUU(); l != nil {
		l.startQR()
	}
}

func uuLogout() {
	if l := loadUU(); l != nil {
		l.logout()
	}
}

func uuRefresh() {
	if l := loadUU(); l != nil {
		l.refresh()
	}
}
