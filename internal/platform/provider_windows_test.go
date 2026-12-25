//go:build windows

package platform

import "testing"

// A screen being watched asks for the monitors with each picture, 30 or 60 times a second, for hours.
// Go ends the process at the 2000th callback made for Windows.
func TestWatchingForLong(t *testing.T) {
	p := &winProvider{}
	for range 2500 {
		if len(rawMonitors()) == 0 {
			t.Skip("no monitor here")
		}
		if _, err := p.ListWindows(); err != nil {
			t.Fatal(err)
		}
	}
}
