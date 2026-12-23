package host_test

import (
	"os"
	"runtime"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"anyremote/internal/platform"
)

func init() {
	if os.Getenv("ANYREMOTE_LIVE_PHONE_DESK") != "" {
		runtime.LockOSThread() // AppKit wants the main thread
	}
}

// The Mac's phone-shaped screen starts this binary again as its display mode switcher, and puts
// windows in place with AppKit's word on the screens, which takes an app's main loop.
func TestMain(m *testing.M) {
	platform.RunHelper(os.Args)
	if os.Getenv("ANYREMOTE_LIVE_PHONE_DESK") == "" {
		os.Exit(m.Run())
	}
	go func() {
		code := m.Run()
		platform.SettleDisplays() // or the monitor may stay blurry
		os.Exit(code)
	}()
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
		panic(err)
	}
	app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
	app.Send(objc.RegisterName("setActivationPolicy:"), 1) // no Dock icon
	app.Send(objc.RegisterName("run"))
}
