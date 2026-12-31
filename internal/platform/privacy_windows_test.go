package platform

import (
	"os"
	"runtime"
	"testing"
	"time"
)

// Opt in on a disposable interactive Windows desktop. Show a white test patch
// under the curtain and check the same GDI path the host uses for video.
func TestWindowsPrivacyDesktop(t *testing.T) {
	if os.Getenv("SNOWREMOTE_TEST_DESKTOP") != "1" {
		t.Skip("requires a dedicated Windows test desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := &winProvider{}
	testWindow(t, "SnowRemote test", 0, 0x80000000|6, fitRect{50, 50, 250, 250}) // SS_WHITERECT
	check := func() {
		t.Helper()
		pix, err := grab(0, 140, 140, 4, 4, false)
		if err != nil || pix[0] < 180 || pix[1] < 180 || pix[2] < 180 {
			t.Fatalf("test patch not visible in captured desktop: %x %v", pix, err)
		}
	}
	check()
	if err := p.ShowPrivacyCurtain(func() { t.Error("unexpected local exit") }); err != nil {
		t.Fatal(err)
	}
	defer p.HidePrivacyCurtain()
	pump(time.Second)
	check()
	p.HidePrivacyCurtain()
	pump(200 * time.Millisecond)
	check()
}
