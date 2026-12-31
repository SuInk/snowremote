package clientconn

import (
	"testing"
	"time"

	"anyremote/internal/protocol"
	"github.com/gorilla/websocket"
)

func TestStreamControlsReturnWhileWriterBlocked(t *testing.T) {
	// Hold the writer as if a socket write were waiting for a weak link. No
	// network operation may run on the caller, even when leaving and reopening.
	c := &Client{ws: &websocket.Conn{}, closed: make(chan struct{}), streamControls: make(chan protocol.Envelope, 16)}
	c.writeMu.Lock()
	defer func() { close(c.closed); c.writeMu.Unlock() }()
	done := make(chan error, 1)
	go func() {
		for _, post := range []func() error{
			c.RefreshState, c.StopAudio, c.StopWindowStream,
			func() error { return c.RestoreWindows(1) },
			c.StartAudio,
			func() error { return c.StartWindowStream(2, 30, 640, 80, false) },
			func() error { return c.RequestKeyframe(2) },
		} {
			if err := post(); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("stream controls waited on network I/O")
	}
	for _, want := range []protocol.MessageType{
		protocol.MsgListState, protocol.MsgAudioStop, protocol.MsgStopWindowStream, protocol.MsgRestoreWindows,
		protocol.MsgAudioStart, protocol.MsgStartWindowStream, protocol.MsgKeyframeRequest,
	} {
		select {
		case env := <-c.streamControls:
			if env.Type != want {
				t.Fatalf("got %s, want %s", env.Type, want)
			}
		default:
			t.Fatalf("lost %s", want)
		}
	}
}

func TestStreamControlsDoNotOutliveConnection(t *testing.T) {
	c := &Client{ws: &websocket.Conn{}, closed: make(chan struct{}), streamControls: make(chan protocol.Envelope, 1)}
	close(c.closed)
	if c.StopWindowStream() == nil || len(c.streamControls) > 0 {
		t.Fatal("queued on a closed connection")
	}
}
