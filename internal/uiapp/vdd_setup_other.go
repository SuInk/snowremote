//go:build !windows

package uiapp

import "github.com/egoist/mygo/ui"

// RunHelper is a no-op outside Windows.
func RunHelper([]string) {}

type windowsVDDSetup struct{}

func (*App) windowsVDDRows() []func(*ui.Context) { return nil }
