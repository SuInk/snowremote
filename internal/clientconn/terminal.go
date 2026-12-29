package clientconn

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"

	"anyremote/internal/protocol"
)

// CreateShell waits for the host's reply. The reply is a full snapshot, so
// match a unique title instead of guessing which concurrent creation was ours.
func (c *Client) CreateShell(ctx context.Context) (string, error) {
	title := "MCP " + rand.Text()[:12]
	ch, forget, err := c.ask(protocol.MsgTermCreate, protocol.TermCreateRequest{
		Title: title, Cols: 120, Rows: 36,
	})
	if err != nil {
		return "", err
	}
	defer forget()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-c.closed:
		return "", io.ErrClosedPipe
	case env := <-ch:
		if env.Type == protocol.MsgError {
			var e protocol.ErrorPayload
			if err := json.Unmarshal(env.Payload, &e); err != nil {
				return "", err
			}
			return "", errors.New(e.Message)
		}
		var snap protocol.StateSnapshot
		if err := json.Unmarshal(env.Payload, &snap); err != nil {
			return "", err
		}
		for _, term := range snap.Sessions {
			if term.Title == title && term.Running {
				return term.SessionID, nil
			}
		}
		return "", errors.New("new terminal not running")
	}
}

// WatchTerm subscribes without resizing other viewers. The callback must not
// block the read loop. Use a dedicated client and close it to unsubscribe.
func (c *Client) WatchTerm(id string, output func([]byte)) error {
	c.registerTermSink(id, output)
	return c.sendControl(protocol.MsgTermAttach, protocol.TermAttachRequest{SessionID: id})
}

// SendTermInput reports transport failures instead of silently dropping input
// as a resumable UI terminal does during reconnection.
func (c *Client) SendTermInput(id string, data []byte) error {
	return c.sendControl(protocol.MsgTermInput, protocol.TermDataPayload{SessionID: id, Data: data})
}
