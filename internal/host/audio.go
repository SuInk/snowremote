package host

import (
	"context"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// The computer's sound (远程声音): captured while a device asks for it, sent on the WebRTC audio
// channel when the direct path is up, else on the WebSocket. Packets that can't go at once are
// dropped: late sound is only a delay.

func (c *clientConn) startAudio(reqID string) {
	ac, ok := c.srv.plat.(platform.AudioCapturer)
	if !ok {
		c.sendError(reqID, "audio_unavailable", "this computer can't send its sound")
		return
	}
	c.audioMu.Lock()
	if c.audioCancel != nil {
		c.audioMu.Unlock()
		return // already on
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.audioCancel = cancel
	c.audioMu.Unlock()

	err := ac.StartAudio(ctx, func(pk platform.AudioPacket) {
		c.sendAudio(protocol.VideoFrame{
			Codec:       protocol.CodecAAC,
			Width:       uint32(pk.SampleRate),
			Height:      uint32(pk.Channels),
			TimestampUs: pk.TimestampUs,
			FrameSeq:    c.audioSeq.Add(1),
			Data:        pk.Data,
		})
	})
	if err != nil {
		c.stopAudio()
		c.sendError(reqID, "audio_start_failed", err.Error())
	}
}

func (c *clientConn) stopAudio() {
	c.audioMu.Lock()
	cancel := c.audioCancel
	c.audioCancel = nil
	c.audioMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (c *clientConn) sendAudio(vf protocol.VideoFrame) {
	c.rtcMu.Lock()
	peer := c.rtc
	c.rtcMu.Unlock()
	if c.preferRTC.Load() && peer != nil && peer.IsConnected() && peer.HasAudioChannel() {
		if peer.SendAudio(vf) == nil {
			return
		}
	}
	select {
	case c.audioOut <- vf:
		return
	default:
	}
	select { // full: drop the oldest packet, keep the newest
	case <-c.audioOut:
	default:
	}
	select {
	case c.audioOut <- vf:
	default:
	}
}
