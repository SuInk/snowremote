package clientconn

import (
	"time"

	"anyremote/internal/protocol"
)

// surelyGone is how long after the computer's last word the connection can't be there any more: the
// computer ends one it hears nothing on for 28 seconds (wsReadTimeout in internal/host).
const surelyGone = 40 * time.Second

// CheckAlive asks the computer for an answer and ends the connection (OnDisconnect) when nothing
// comes from it within wait, or at once when it must be gone. Anything that comes gives it the usual
// time again.
func (c *Client) CheckAlive(wait time.Duration) {
	// By the clock on the wall: the other one, which the read deadline goes by, may stand still
	// while the phone sleeps.
	if at := c.heard.Load(); at != 0 && time.Now().UnixNano()-at > int64(surelyGone) {
		_ = c.ws.SetReadDeadline(time.Now())
		return
	}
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
