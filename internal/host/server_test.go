package host_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
	"anyremote/internal/transport"
)

func TestEndToEndAuthCatalogAndPersistentPTY(t *testing.T) {
	hostDir := t.TempDir()
	clientDir := t.TempDir()

	srv, err := host.NewServer(host.Config{
		ListenAddr: "127.0.0.1:0",
		ConfigDir:  hostDir,
		FixedPIN:   "654321",
		Advertise:  false,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Shutdown()

	endpoint := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	clientStore, err := auth.LoadOrCreateStore(clientDir, "")
	if err != nil {
		t.Fatalf("LoadOrCreateStore: %v", err)
	}

	// 1. Untrusted client without PIN must be rejected with ErrPINRequired
	_, _, err = clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: endpoint,
		PIN:      "",
		Store:    clientStore,
	})
	if !errors.Is(err, clientconn.ErrPINRequired) {
		t.Fatalf("expected ErrPINRequired, got %v", err)
	}

	// 2. First connection with valid PIN pairs Ed25519 key and returns App Catalog snapshot
	snapCh := make(chan protocol.StateSnapshot, 8)
	cli1, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: endpoint,
		PIN:      "654321",
		Store:    clientStore,
		Callbacks: clientconn.Callbacks{
			OnSnapshot: func(s protocol.StateSnapshot) {
				select {
				case snapCh <- s:
				default:
				}
			},
		},
	})
	if err != nil {
		t.Fatalf("Connect with PIN failed: %v", err)
	}

	foundPresets := map[string]bool{}
	for _, app := range snap.Apps {
		foundPresets[app.ID] = true
		t.Logf("Discovered App Preset: id=%s name=%s gui=%v cli=%v windows=%d",
			app.ID, app.Name, app.InstalledGUI, app.InstalledCLI, len(app.Windows))
	}
	for _, must := range []string{"antigravity", "claude", "codex"} {
		if !foundPresets[must] {
			t.Fatalf("missing built-in preset %q in catalog snapshot", must)
		}
	}

	// 3. Spawn persistent headless PTY session, send command, disconnect, and verify RingBuffer survives!
	if err := cli1.CreateTerm(protocol.TermCreateRequest{
		Command: "/bin/sh",
		Cols:    80,
		Rows:    24,
	}); err != nil {
		t.Fatalf("CreateTerm: %v", err)
	}

	var sessionID string
	deadline := time.After(5 * time.Second)
	for sessionID == "" {
		select {
		case s := <-snapCh:
			if len(s.Sessions) > 0 {
				sessionID = s.Sessions[0].SessionID
			}
		case <-deadline:
			t.Fatal("timed out waiting for PTY session creation snapshot")
		}
	}

	rc1, err := cli1.OpenTermConn(sessionID, 80, 24)
	if err != nil {
		t.Fatalf("OpenTermConn: %v", err)
	}
	_, _ = rc1.Write([]byte("echo PERSISTENT_PTY_MARKER_42\n"))

	waitForOutput(t, rc1, "PERSISTENT_PTY_MARKER_42")

	// Simulate mobile client disconnecting completely (lock screen / network drop)
	_ = rc1.Close()
	_ = cli1.Close()

	// 4. Reconnect WITHOUT PIN (already Ed25519-trusted!) and verify PTY session + scrollback buffer survived!
	cli2, snap2, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: endpoint,
		PIN:      "", // Zero PIN on trusted reconnect!
		Store:    clientStore,
	})
	if err != nil {
		t.Fatalf("Trusted reconnect without PIN failed: %v", err)
	}
	defer cli2.Close()

	if len(snap2.Sessions) != 1 || !snap2.Sessions[0].Running {
		t.Fatalf("expected persistent PTY session to still be running after client disconnect, got %+v", snap2.Sessions)
	}

	rc2, err := cli2.OpenTermConn(sessionID, 100, 30)
	if err != nil {
		t.Fatalf("Re-attach OpenTermConn failed: %v", err)
	}
	defer rc2.Close()

	// Must immediately replay PERSISTENT_PTY_MARKER_42 from the 1MiB RingBuffer!
	waitForOutput(t, rc2, "PERSISTENT_PTY_MARKER_42")
}

func TestWebRTCChunkedFrameTransport(t *testing.T) {
	gotFrame := make(chan protocol.VideoFrame, 1)
	connectedOffer := make(chan struct{}, 1)
	connectedAnswer := make(chan struct{}, 1)

	var offerPeer, answerPeer *transport.Peer
	var err error

	offerPeer, offerSDP, err := transport.NewOfferPeer(nil, transport.PeerCallbacks{
		HoldTrickle: true,
		OnFrame: func(vf protocol.VideoFrame) {
			select {
			case gotFrame <- vf:
			default:
			}
		},
		OnCandidate: func(c protocol.WebRTCCandidatePayload) {
			if answerPeer != nil {
				_ = answerPeer.AddCandidate(c)
			}
		},
		OnState: func(connected bool) {
			if connected {
				select {
				case connectedOffer <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("NewOfferPeer: %v", err)
	}
	defer offerPeer.Close()

	answerPeer, ansSDP, err := transport.NewAnswerPeer(offerSDP, nil, transport.PeerCallbacks{
		OnCandidate: func(c protocol.WebRTCCandidatePayload) {
			_ = offerPeer.AddCandidate(c)
		},
		OnState: func(connected bool) {
			if connected {
				select {
				case connectedAnswer <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("NewAnswerPeer: %v", err)
	}
	defer answerPeer.Close()
	offerPeer.StartTrickle() // publish the answer peer before ICE callbacks can access it

	if err := offerPeer.ApplyAnswer(ansSDP); err != nil {
		t.Fatalf("ApplyAnswer: %v", err)
	}

	select {
	case <-connectedOffer:
	case <-time.After(5 * time.Second):
		t.Fatal("WebRTC offer peer did not reach Connected")
	}
	select {
	case <-connectedAnswer:
	case <-time.After(5 * time.Second):
		t.Fatal("WebRTC answer peer did not reach Connected")
	}

	// Wait briefly for SCTP DataChannels OnOpen
	time.Sleep(80 * time.Millisecond)

	// Send a 140 KB synthetic Retina window frame (tests multi-chunk 32KB split & reassembly!)
	payload := bytes.Repeat([]byte{0xFF, 0xD8, 0xAA, 0x55}, 35*1024)
	sent := protocol.VideoFrame{
		Codec:       protocol.CodecJPEG,
		WindowID:    9988,
		Width:       2560,
		Height:      1600,
		TimestampUs: 123456789,
		Data:        payload,
	}
	if err := answerPeer.SendVideoFrame(sent); err != nil {
		t.Fatalf("SendVideoFrame: %v", err)
	}

	select {
	case recv := <-gotFrame:
		if recv.WindowID != 9988 || recv.Width != 2560 || !bytes.Equal(recv.Data, payload) {
			t.Fatalf("corrupted reassembled WebRTC frame: got wid=%d len=%d", recv.WindowID, len(recv.Data))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for multi-chunk WebRTC video frame")
	}
}

func waitForOutput(t *testing.T, r *clientconn.RemoteTermConn, needle string) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		var acc strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				acc.Write(buf[:n])
				if strings.Contains(acc.String(), needle) {
					close(done)
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for terminal output %q", needle)
	}
}
