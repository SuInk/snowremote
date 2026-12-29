//go:build !windows

package uiapp

import "github.com/egoist/mygo/ui"

type windowsMicSetup struct{}

func (*App) renderWindowsMic(*ui.Context) {}
