package clientconn

import (
	"context"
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

// MeasureRTT times three round trips to the computer and tells OnRTT the quickest: the first after a
// quiet while is slow when the phone's Wi-Fi was dozing. While one is under way another does nothing.
func (c *Client) MeasureRTT() {
	if !c.measuring.CompareAndSwap(false, true) {
		return
	}
	defer c.measuring.Store(false)
	ctx, cancel := context.WithTimeout(context.Background(), clientReadTimeout)
	defer cancel()
	best := int64(-1)
	for range 3 {
		sent := time.Now()
		ch, forget, err := c.ask(protocol.MsgPing, protocol.PingPayload{ClientTimeMs: sent.UnixMilli()})
		if err != nil {
			break
		}
		var p protocol.PingPayload
		err = c.await(ctx, ch, &p)
		took := time.Since(sent).Milliseconds()
		forget()
		if err != nil {
			break
		}
		if best < 0 || took < best {
			best = took
		}
	}
	if best < 0 {
		return
	}
	c.rttMs.Store(best)
	if c.cb.OnRTT != nil {
		c.cb.OnRTT(best)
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
