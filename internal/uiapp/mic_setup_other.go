//go:build !windows

package uiapp

import "github.com/egoist/mygo/ui"

type windowsMicSetup struct{}

func (*App) windowsMicRows() []func(*ui.Context) { return nil }
