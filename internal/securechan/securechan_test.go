package securechan

import (
	"bytes"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"anyremote/internal/auth"
)

func store(t *testing.T) *auth.Store {
	t.Helper()
	s, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func pair(t *testing.T, phone, host *auth.Store) (*Channel, *Channel, error) {
	t.Helper()
	type result struct {
		c   *Channel
		err error
	}
	done := make(chan result, 1)
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			done <- result{nil, err}
			return
		}
		defer ws.Close()
		_ = ws.SetReadDeadline(time.Now().Add(10 * time.Second))
		c, err := Server(ws, host.Identity(), time.Second)
		done <- result{c, err}
		if err == nil {
			<-stop
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(stop) })
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.Close() })
	_ = ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	c, err := Client(ws, phone, host.Identity().DeviceID, time.Second)
	if err != nil {
		return nil, nil, err
	}
	r := <-done
	return c, r.c, r.err
}

func TestDeviceTLS(t *testing.T) {
	phone, host := store(t), store(t)
	c, h, err := pair(t, phone, host)
	if err != nil {
		t.Fatal(err)
	}
	if c.PeerKey != host.Identity().PublicKeyBase64() || h.PeerKey != phone.Identity().PublicKeyBase64() || c.Binding != h.Binding || c.Binding == (Transcript{}) {
		t.Fatal("wrong device or binding")
	}
	for _, ch := range []*Channel{c, h} {
		state := ch.conn.ConnectionState()
		if state.Version != tls.VersionTLS13 || state.CurveID != tls.X25519MLKEM768 || len(state.PeerCertificates) != 1 {
			t.Fatal("expected mutual hybrid TLS 1.3")
		}
	}
	// New TLS sessions reuse the pinned identity but must not reuse approval codes.
	phone.PinHostKey(c.PeerID, c.PeerKey)
	next, _, err := pair(t, phone, host)
	if err != nil || next.Binding == c.Binding {
		t.Fatalf("reconnect: %v", err)
	}
	for _, payload := range [][]byte{nil, []byte("abc"), bytes.Repeat([]byte{7}, 3<<20)} {
		done := make(chan error, 1)
		go func() { done <- c.WriteMessage(websocket.BinaryMessage, payload) }()
		kind, msg, err := h.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage || !bytes.Equal(msg, payload) {
			t.Fatalf("binary: %d, %v", kind, err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if err := h.WriteMessage(websocket.TextMessage, []byte("ok")); err != nil {
			t.Fatal(err)
		}
		if b, err := c.ReadHandshake(); err != nil || string(b) != "ok" {
			t.Fatalf("reply: %v", err)
		}
	}
}

func TestFullHostPin(t *testing.T) {
	phone, host := store(t), store(t)
	phone.PinHostKey(host.Identity().DeviceID, store(t).Identity().PublicKeyBase64())
	if _, _, err := pair(t, phone, host); !errors.Is(err, ErrHostIDMismatch) {
		t.Fatalf("wrong saved key: %v", err)
	}
}

func TestPairingProof(t *testing.T) {
	for _, password := range []string{"RIGHT234", "WRONG234"} {
		c, h, err := pair(t, store(t), store(t))
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			err := h.VerifyPIN("RIGHT234")
			if err != nil {
				_ = h.WriteMessage(websocket.TextMessage, []byte("e=invalid-proof"))
			}
			done <- err
		}()
		clientErr, hostErr := c.ProvePIN(password), <-done
		if password == "RIGHT234" {
			if clientErr != nil || hostErr != nil {
				t.Fatalf("proof failed: %v %v", clientErr, hostErr)
			}
		} else if !errors.Is(clientErr, ErrPairing) || !errors.Is(hostErr, ErrPairing) {
			t.Fatalf("wrong PIN: %v %v", clientErr, hostErr)
		}
	}
}

func TestHandshakeSizeLimit(t *testing.T) {
	c, h, err := pair(t, store(t), store(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.conn.Write([]byte{websocket.TextMessage, 0xff, 0xff, 0xff, 0xff}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.ReadHandshake(); !errors.Is(err, ErrOpen) {
		t.Fatal(err)
	}
}
