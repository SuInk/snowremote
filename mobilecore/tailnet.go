package mobilecore

import (
	"encoding/json"
	"net"

	"anyremote/internal/clientconn"
	"anyremote/internal/tailnet"
)

// EventTailnet carries a TailnetEvent whenever this app's own Tailscale node changes: signing in
// (with "authURL" to open), on the tailnet, its address and the other devices on it; or when its
// accounts do.
const EventTailnet = "tailnet"

// TailnetEvent is the node's status, with the accounts signed in to on this device and the one in use
// ("" while another is being added).
type TailnetEvent struct {
	tailnet.Status
	NodeName string            `json:"nodeName,omitempty"`
	Accounts []tailnet.Account `json:"accounts"`
	Active   string            `json:"active"`
}

func (c *Core) tailnetEvent(st tailnet.Status) TailnetEvent {
	ev := TailnetEvent{Status: st, NodeName: st.NodeName()}
	ev.Accounts, ev.Active = c.tailnets.List()
	return ev
}

// SetLocalDeviceName updates future connection requests and the built-in
// node without signing out or interrupting existing remote sessions.
func (c *Core) SetLocalDeviceName(name string) error {
	c.store.SetDeviceName(name)
	id := c.store.Identity()
	return c.tailnets.SetHostname(tailnet.Hostname(id.DeviceName, id.DeviceID))
}

// TailnetStart runs this app's own Tailscale node (no Tailscale app or VPN needed), with the account
// used last. controlURL is for the first start of all: a self-hosted control server such as Headscale,
// "" for Tailscale's own. A node not yet signed in reports an "authURL" (EventTailnet) for the person
// to open and sign in at.
func (c *Core) TailnetStart(controlURL string) error {
	c.watchTailnet()
	return c.tailnets.Start(controlURL)
}

func (c *Core) watchTailnet() {
	c.tailnetWatch.Do(func() {
		tailnet.Watch(func(st tailnet.Status) {
			c.tailnets.Note(st)
			c.emit(EventTailnet, c.tailnetEvent(st))
		})
	})
}

// TailnetStop stops the node; it stays signed in for the next TailnetStart.
func (c *Core) TailnetStop() { tailnet.Stop() }

// TailnetAdd starts signing in to another account, at Headscale's controlURL or Tailscale's own ("").
// The account in use stays signed in; TailnetCancelAdd goes back to it.
func (c *Core) TailnetAdd(controlURL string) error {
	return c.changeTailnet(func() error { return c.tailnets.Add(controlURL) })
}

// TailnetCancelAdd gives up adding an account and goes back to the one in use before.
func (c *Core) TailnetCancelAdd() error { return c.changeTailnet(c.tailnets.Cancel) }

// TailnetUse switches to another account signed in to on this device.
func (c *Core) TailnetUse(id string) error {
	return c.changeTailnet(func() error { return c.tailnets.Use(id) })
}

// TailnetRemove signs an account out and forgets it.
func (c *Core) TailnetRemove(id string) error {
	return c.changeTailnet(func() error { return c.tailnets.Remove(id) })
}

// changeTailnet has the node change accounts. A connection through it can't outlive that.
func (c *Core) changeTailnet(change func() error) error {
	c.watchTailnet()
	if cli := c.client(); cli != nil && cli.Route() == "tailnet" {
		c.Disconnect()
	}
	err := change()
	c.emit(EventTailnet, c.tailnetEvent(tailnet.Current()))
	return err
}

// TailnetLogout signs the account in use out and forgets it.
func (c *Core) TailnetLogout() error {
	if _, active := c.tailnets.List(); active != "" {
		return c.TailnetRemove(active)
	}
	return tailnet.Logout()
}

// TailnetStatusJSON is the node's TailnetEvent as JSON.
func (c *Core) TailnetStatusJSON() string {
	b, _ := json.Marshal(c.tailnetEvent(tailnet.Current()))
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
		// The lookup can overlap a WebRTC upgrade or a device switch.
		// Only merge the two fields that belong to this lookup.
		c.mu.Lock()
		if c.cli != cli || c.state.Phase != PhaseConnected {
			c.mu.Unlock()
			return
		}
		c.state.TailnetPath, c.state.TailnetAddr = s.TailnetPath, s.TailnetAddr
		s = c.state
		c.mu.Unlock()
		c.emit(EventState, s)
		go cli.MeasureRTT()
	}
}
