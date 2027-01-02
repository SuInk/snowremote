package platform

import "sync/atomic"

var phoneFitDisabled atomic.Bool

// SetPhoneFitDisabled controls whether Windows host automatically resizes foreground windows /
// turns displays to match a phone's aspect ratio.
func SetPhoneFitDisabled(disabled bool) {
	phoneFitDisabled.Store(disabled)
}

// PhoneFitDisabled reports whether automatic phone window/display fitting is disabled.
func PhoneFitDisabled() bool {
	return phoneFitDisabled.Load()
}
