package mobilecore

import (
	"context"

	"anyremote/internal/protocol"
)

// A group listing and a partial discovery reply may lack capability metadata.
// Only a versioned direct host can be identified as predating device groups.
func upgradeForPairing(host protocol.HostInfo, source string) bool {
	return source != "group" && host.Version != "" && !host.DeviceGroup
}

// EventSessions lists the other computers connected to this device. A computer
// that is on screen belongs to its own Core instead.
const EventSessions = "sessions"

// DisconnectRetained closes a background connection. Empty ID closes all.
func (c *Core) DisconnectRetained(id string) { c.sessions.Disconnect(id) }

// OpenSplit takes an existing connection, without dialing, asking for approval
// or creating another device identity. Window IDs and decoders are per pane.
// Call CloseSplit when the pane is dismissed, including on view disposal.
func (c *Core) OpenSplit(id string, listener Listener) *Core {
	if !c.sessions.Has(id) || c.splitDone != nil {
		return nil
	}
	side := &Core{store: c.store, iconDir: c.iconDir, deviceName: c.deviceName,
		sessions: c.sessions, listener: listener, expectHost: id, splitDone: make(chan struct{}),
		state: StateEvent{Phase: PhaseConnecting}, frames: make(chan protocol.VideoFrame, 1),
		video: make(chan protocol.VideoFrame, 120), audio: make(chan protocol.VideoFrame, 32)}
	side.dial(context.Background(), 0, "", nil, id, "", nil, false)
	if side.client() == nil {
		return nil
	}
	go side.pumpFrames(side.frames)
	go side.pumpFrames(side.video)
	return side
}

func (c *Core) CloseSplit() {
	if c.splitDone == nil {
		return
	}
	c.splitOnce.Do(func() {
		close(c.splitDone)
		c.mu.Lock()
		c.seq++
		cli := c.cli
		c.cli = nil
		c.typingTo = ""
		c.mu.Unlock()
		c.sessions.Keep(cli)
	})
}
