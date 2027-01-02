package remotedesk

import (
	"context"
	"testing"
	"time"

	"anyremote/internal/protocol"
	"anyremote/internal/rdpconn"
	"anyremote/internal/sshconn"
	"anyremote/internal/vncconn/vnctest"
)

func TestVNCKeyHoldAndReleaseOnClose(t *testing.T) {
	srv, err := vnctest.Start("pw", 320, 200, [3]byte{20, 40, 60})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sess, err := Dial(ctx, sshconn.Host{Addr: srv.Addr, Port: srv.Port, Kind: sshconn.KindVNC}, "pw", Options{})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = sess.Run(func() {})
		close(done)
	}()

	sess.Input(protocol.InputEvent{Kind: protocol.InputKeyDown, Key: "ctrl"})
	sess.Input(protocol.InputEvent{Kind: protocol.InputKeyDown, Key: "w"})
	sess.Input(protocol.InputEvent{Kind: protocol.InputKeyDown, Key: "right"})
	sess.Input(protocol.InputEvent{Kind: protocol.InputKeyUp, Key: "w"})
	sess.Input(protocol.InputEvent{Kind: protocol.InputKeyUp, Key: "ctrl"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(srv.Keys()) < 3 {
		time.Sleep(10 * time.Millisecond)
	}
	_ = sess.Close()
	<-done

	keys := srv.Keys()
	if len(keys) < 3 || keys[0] != 0xffe3 || keys[1] != 'w' || keys[2] != 0xff53 {
		t.Fatalf("unexpected VNC keys: %x", keys)
	}
}

func TestRDPKeyHoldAndReleaseOnClose(t *testing.T) {
	srv, err := rdpconn.StartTestServer("alice", "pw", 640, 480)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sess, err := Dial(ctx, sshconn.Host{Addr: srv.Addr, Port: srv.Port, User: "alice", Kind: sshconn.KindRDP}, "pw", Options{})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = sess.Run(func() {})
		close(done)
	}()

	sess.Input(protocol.InputEvent{Kind: protocol.InputKeyDown, Key: "w"})
	sess.Input(protocol.InputEvent{Kind: protocol.InputKeyDown, Key: "up"})
	sess.Input(protocol.InputEvent{Kind: protocol.InputKeyUp, Key: "w"})
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	<-done
}
