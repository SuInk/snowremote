package clientconn

import (
	"context"
	"time"

	"anyremote/internal/protocol"
)

// surelyGone is how long after the computer's last word the connection can't be there any more: the
// computer ends one it hears nothing on for 28 seconds (wsReadTimeout in internal/host).
const surelyGone = 40 * time.Second

// leftoverFor is how long after the check began what is read may still be from before: the system
// kept it for the app while that slept, and it says nothing of the connection now.
const leftoverFor = 500 * time.Millisecond

// CheckAlive asks the computer for an answer and ends the connection (OnDisconnect) when none comes
// within wait, or at once when it must be gone. quiet is called, once, if there is none within
// quietFor. It returns whether the connection still works.
func (c *Client) CheckAlive(wait, quietFor time.Duration, quiet func()) bool {
	// By the clock on the wall: the other one, which the read deadline goes by, may stand still
	// while the phone sleeps.
	if at := c.heard.Load(); at != 0 && time.Now().UnixNano()-at > int64(surelyGone) {
		c.wire.giveUp()
		return false
	}
	began := time.Now()
	asked := began.UnixMilli()
	go func() { // into a dead connection it may wait
		if err := c.sendControl(protocol.MsgPing, protocol.PingPayload{ClientTimeMs: asked}); err != nil {
			_ = c.Close()
		}
	}()
	tk := time.NewTicker(20 * time.Millisecond)
	defer tk.Stop()
	for {
		if c.answered.Load() >= asked || c.heard.Load() > began.Add(leftoverFor).UnixNano() {
			return true
		}
		gone := time.Since(began)
		if gone >= wait {
			c.wire.giveUp()
			return false
		}
		if quiet != nil && gone >= quietFor {
			quiet()
			quiet = nil
		}
		select {
		case <-c.closed:
			return false
		case <-tk.C:
		}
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
	if cb := c.callbacks(); cb.OnRTT != nil {
		cb.OnRTT(best)
	}
}

// ResumeDirect gives a working peer a chance to stay up after foregrounding.
// This runs alongside CheckAlive: the control socket and video can take
// different routes, so a pong on the former cannot validate the latter.
func (c *Client) ResumeDirect() {
	if c.forceTCP.Load() || !c.rtcChecking.CompareAndSwap(false, true) {
		return
	}
	defer c.rtcChecking.Store(false)
	c.rtcMu.Lock()
	peer := c.rtc
	c.rtcMu.Unlock()
	if peer != nil && peer.CheckPath(550*time.Millisecond) {
		return
	}
	c.rtcMu.Lock()
	if c.rtc != peer { // a newer offer already took its place
		c.rtcMu.Unlock()
		return
	}
	c.rtcAnew = true
	c.rtcMu.Unlock()
	c.kickRTC()
}

// RestartDirect asks for a fresh offer without waiting for ICE to time out.
func (c *Client) RestartDirect() {
	c.rtcMu.Lock()
	c.rtcAnew = true
	c.rtcMu.Unlock()
	c.kickRTC()
}
