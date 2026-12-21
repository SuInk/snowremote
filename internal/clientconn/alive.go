package clientconn

import (
	"time"

	"anyremote/internal/protocol"
)

// CheckAlive asks the computer for an answer and ends the connection (OnDisconnect) when nothing
// comes from it within wait. Anything that comes gives it the usual time again.
func (c *Client) CheckAlive(wait time.Duration) {
	_ = c.ws.SetReadDeadline(time.Now().Add(wait))
	if err := c.sendControl(protocol.MsgPing, protocol.PingPayload{ClientTimeMs: time.Now().UnixMilli()}); err != nil {
		_ = c.Close()
	}
}

// RestartDirect makes the direct (WebRTC) path anew at once. After the app was suspended its sockets
// are dead, but it counts as connected until ICE gives up on it: for some 10 seconds the computer
// would go on sending pictures into it that never arrive.
func (c *Client) RestartDirect() {
	c.rtcMu.Lock()
	c.rtcAnew = true
	c.rtcMu.Unlock()
	c.kickRTC()
}
