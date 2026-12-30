//go:build !windows

package platform

import "errors"

// LANAccess: no firewall here that SnowRemote needs a rule in.
func LANAccess() LANState { return LANOpen }

func AllowLAN() error { return errors.ErrUnsupported }
