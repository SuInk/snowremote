//go:build !windows

package platform

import "errors"

func AdminControl() AdminState { return AdminUnsupported }

func SetAdminControl(on bool) error { return errors.ErrUnsupported }

func ActiveRDP() bool { return false }

func ReturnToConsole() error { return errors.ErrUnsupported }
