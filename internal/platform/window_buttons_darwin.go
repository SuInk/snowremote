//go:build darwin && !ios

package platform

import (
	"sync"

	"github.com/ebitengine/purego"
)

var (
	winButtonsOnce sync.Once
	winButtonsFn   func(winPtr uintptr, hidden int32)
)

// SetWindowButtonsHidden shows or hides the macOS traffic-light buttons of the given NSWindow.
func SetWindowButtonsHidden(winHandle uintptr, hidden bool) {
	if winHandle == 0 {
		return
	}
	winButtonsOnce.Do(func() {
		p, err := NewProvider()
		if err != nil {
			return
		}
		lib := p.(*darwinProvider).lib
		if _, err := purego.Dlsym(lib, "ar_set_window_buttons_hidden"); err != nil {
			return
		}
		purego.RegisterLibFunc(&winButtonsFn, lib, "ar_set_window_buttons_hidden")
	})
	if winButtonsFn == nil {
		return
	}
	var h int32
	if hidden {
		h = 1
	}
	winButtonsFn(winHandle, h)
}
