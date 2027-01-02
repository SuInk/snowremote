package host

import (
	"crypto/sha256"
	"errors"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// Text between this computer and a device, as clipboard_sync: what a device sends lands on this
// computer's clipboard, and what is sent to it on the device's. Never logged.

// sentText is text sent to a device, while this computer's own clipboard stays as it was.
type sentText struct {
	text   string
	change int64 // the clipboard's change count then
}

// applyClipboard reports a successful image write or a text event to deliver. Explicit messages
// still arrive for intentional repeats, without putting the same item on the
// clipboard again. The platform hides our own writes but exposes their change ID.
func (s *Server) applyClipboard(cp protocol.ClipboardPayload) bool {
	image := cp.Text == ""
	var hash [32]byte
	if image {
		if len(cp.ImagePNG) == 0 || len(cp.ImagePNG) > protocol.MaxClipboardImage {
			return false
		}
		hash = sha256.Sum256(cp.ImagePNG)
	} else {
		if len(cp.Text) > protocol.MaxClipboardText {
			return false
		}
		hash = sha256.Sum256([]byte(cp.Text))
	}
	s.clipWriteMu.Lock()
	defer s.clipWriteMu.Unlock()
	if hash == s.clipWriteHash && image == s.clipWriteImage && s.clipWriteChange > 0 {
		if _, change, _ := s.plat.ReadClipboard(s.clipWriteChange); change == s.clipWriteChange {
			return image || cp.Chat
		}
	}
	if image {
		ic, ok := s.plat.(platform.ImageClipboard)
		if !ok || ic.WriteClipboardImage(cp.ImagePNG) != nil {
			return false
		}
	} else if s.plat.WriteClipboard(cp.Text) != nil {
		return false
	}
	s.clipWriteHash, s.clipWriteImage = hash, image
	_, s.clipWriteChange, _ = s.plat.ReadClipboard(-1)
	return true
}

// OnTextReceived is told of text a device put on this computer's clipboard; not of this computer's own app's.
func (s *Server) OnTextReceived(fn func(deviceID, deviceName, text string, chat bool)) {
	s.receivedMu.Lock()
	s.onText = fn
	s.receivedMu.Unlock()
}

// OnDeviceOnline is told each time a device has connected, however soon after it left.
func (s *Server) OnDeviceOnline(fn func(deviceID, deviceName string)) {
	s.receivedMu.Lock()
	s.onOnline = fn
	s.receivedMu.Unlock()
}

func (s *Server) textReceived(c *clientConn, text string, chat bool) {
	s.receivedMu.Lock()
	fn := s.onText
	s.receivedMu.Unlock()
	if fn != nil && c.deviceID != s.HostID() {
		fn(c.deviceID, c.deviceName, text, chat)
	}
}

func (s *Server) deviceOnline(c *clientConn) {
	s.receivedMu.Lock()
	fn := s.onOnline
	s.receivedMu.Unlock()
	if fn != nil && c.deviceID != s.HostID() {
		fn(c.deviceID, c.deviceName)
	}
}

// SendText puts text on a connected device's clipboard, and in its 会话.
func (s *Server) SendText(deviceID, text string) error {
	if len(text) > protocol.MaxClipboardText {
		return errors.New("文字太长了")
	}
	var best *clientConn
	s.clientsMu.Lock()
	for c := range s.clients {
		if c.authed && !c.peek && c.deviceID == deviceID && (best == nil || c.connectedAt.After(best.connectedAt)) {
			best = c
		}
	}
	s.clientsMu.Unlock()
	if best == nil {
		return ErrDeviceAway
	}
	env, err := protocol.NewEnvelope(protocol.MsgClipboardSync, "", protocol.ClipboardPayload{Text: text, Chat: true})
	if err != nil {
		return err
	}
	_, change, _ := s.plat.ReadClipboard(-1)
	s.receivedMu.Lock()
	if s.sentTexts == nil {
		s.sentTexts = map[string]sentText{}
	}
	s.sentTexts[deviceID] = sentText{text, change}
	s.receivedMu.Unlock()
	return best.sendEnvelope(env)
}

// clipboardFor is what a device asking for this computer's clipboard gets: the text last sent to it,
// until something newer is copied here. Its 会话 asks every few seconds, and would otherwise take what
// was copied before that text for a new message.
func (s *Server) clipboardFor(deviceID string) string {
	txt, change, ok := s.plat.ReadClipboard(-1)
	s.receivedMu.Lock()
	sent, found := s.sentTexts[deviceID]
	if found && sent.change != change {
		delete(s.sentTexts, deviceID)
		found = false
	}
	s.receivedMu.Unlock()
	switch {
	case found:
		return sent.text
	case ok && len(txt) <= protocol.MaxClipboardText:
		return txt
	}
	return ""
}
