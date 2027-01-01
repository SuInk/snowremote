//go:build !unix && !windows

package discovery

import "syscall"

func setMDNSSocketReuse(_, _ string, _ syscall.RawConn) error { return nil }
