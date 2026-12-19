//go:build android

package mobilecore

// On Android: name resolution without /etc/resolv.conf, the system's certificate store, and a
// last-resort interface list should the app not have set an InterfaceSource.
import _ "tailscale.com/feature/androidbin"
