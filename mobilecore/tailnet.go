package mobilecore

import (
	"encoding/json"
	"net"

	"anyremote/internal/clientconn"
	"anyremote/internal/tailnet"
)

// EventTailnet carries tailnet.Status whenever this app's own Tailscale node changes: signing in
// (with "authURL" to open), on the tailnet, its address and the other devices on it.
const EventTailnet = "tailnet"

// TailnetStart runs this app's own Tailscale node (no Tailscale app or VPN needed). controlURL is a
// self-hosted control server such as Headscale, "" for Tailscale's own. A node not yet signed in
// reports an "authURL" (EventTailnet) for the person to open and sign in at.
func (c *Core) TailnetStart(controlURL string) error {
	c.mu.Lock()
	if c.tailnetUnwatch == nil {
		c.tailnetUnwatch = tailnet.Watch(func(st tailnet.Status) { c.emit(EventTailnet, st) })
	}
	c.mu.Unlock()
	return tailnet.Start(tailnet.Config{Dir: c.tailnetDir, Hostname: tailnet.Hostname(c.deviceName), ControlURL: controlURL})
}

// TailnetStop stops the node; it stays signed in for the next TailnetStart.
func (c *Core) TailnetStop() { tailnet.Stop() }

// TailnetLogout signs the node out and forgets it.
func (c *Core) TailnetLogout() error { return tailnet.Logout() }

// TailnetStatusJSON is the node's tailnet.Status as JSON.
func (c *Core) TailnetStatusJSON() string {
	b, _ := json.Marshal(tailnet.Current())
	return string(b)
}

// withRoute notes in st whether the connection goes through the tailnet node, and how.
func withRoute(st *StateEvent, cli *clientconn.Client) {
	st.Route, st.TailnetPath, st.TailnetAddr = cli.Route(), "", ""
	if st.Route != "tailnet" {
		return // "wireguard" has no relay to tell apart
	}
	if host, _, err := net.SplitHostPort(st.Endpoint); err == nil {
		st.TailnetPath, st.TailnetAddr = tailnet.PeerPath(host)
	}
}

// refreshRoute updates the connected state when the tailnet's way to the computer changes (it
// usually starts through a relay and goes direct a few seconds later).
func (c *Core) refreshRoute() {
	cli := c.client()
	if cli == nil || cli.Route() != "tailnet" {
		return
	}
	c.mu.Lock()
	s := c.state
	c.mu.Unlock()
	if s.Phase != PhaseConnected {
		return
	}
	before := s
	withRoute(&s, cli)
	if s.TailnetPath != before.TailnetPath || s.TailnetAddr != before.TailnetAddr {
		c.setState(s)
		go cli.MeasureRTT()
	}
}
