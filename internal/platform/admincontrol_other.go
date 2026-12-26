//go:build !windows

package platform

import "errors"

func AdminControl() AdminState { return AdminUnsupported }

func SetAdminControl(on bool) error { return errors.ErrUnsupported }
