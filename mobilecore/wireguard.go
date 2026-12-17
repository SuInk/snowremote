package mobilecore

import (
	"encoding/json"

	"anyremote/internal/wgnet"
)

// EventWireGuard carries wgnet.Status whenever this app's WireGuard network changes: up, its
// addresses, and each peer with its last handshake.
const EventWireGuard = "wireguard"

// WireGuardStart joins the WireGuard network a wg-quick configuration describes (no WireGuard app
// or VPN needed). The peers it lists are the computers to look for and reach.
func (c *Core) WireGuardStart(config string) error {
	c.mu.Lock()
	if c.wgUnwatch == nil {
		c.wgUnwatch = wgnet.Watch(func(st wgnet.Status) { c.emit(EventWireGuard, st) })
	}
	c.mu.Unlock()
	return wgnet.Start(config)
}

// WireGuardStop leaves the network.
func (c *Core) WireGuardStop() { wgnet.Stop() }

// WireGuardStatusJSON is the network's wgnet.Status as JSON.
func (c *Core) WireGuardStatusJSON() string {
	b, _ := json.Marshal(wgnet.Current())
	return string(b)
}

// WireGuardCheck is why config can't be used, "" when it can.
func WireGuardCheck(config string) string {
	if _, err := wgnet.Parse(config); err != nil {
		return err.Error()
	}
	return ""
}

// WireGuardNewKey is a fresh key pair, "private public", as wg-quick writes keys: for a phone that
// has no configuration yet.
func WireGuardNewKey() string {
	priv, pub := wgnet.NewKey()
	return priv + " " + pub
}
