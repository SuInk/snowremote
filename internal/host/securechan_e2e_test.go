package host_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
)

// spyProxy sits between client and host like a relay gateway: it forwards every WebSocket message and
// records it. tamper, when set, may rewrite host->client messages.
type spyProxy struct {
	target string
	tamper func(n int, data []byte) []byte

	mu   sync.Mutex
	seen [][]byte
	text int // text messages, including the very first frame
}

func (p *spyProxy) record(n int, mt int, data []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seen = append(p.seen, append([]byte(nil), data...))
	if mt == websocket.TextMessage {
		p.text++
	}
}

func (p *spyProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	cli, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer cli.Close()
	hostWS, _, err := websocket.DefaultDialer.Dial(p.target, nil)
	if err != nil {
		return
	}
	defer hostWS.Close()

	var mu sync.Mutex
	n := 0
	pump := func(dst, src *websocket.Conn, toClient bool) {
		for {
			mt, data, err := src.ReadMessage()
			if err != nil {
				_ = dst.Close()
				return
			}
			mu.Lock()
			idx := n
			n++
			mu.Unlock()
			p.record(idx, mt, data)
			if toClient && p.tamper != nil {
				data = p.tamper(idx, data)
			}
			if dst.WriteMessage(mt, data) != nil {
				return
			}
		}
	}
	go pump(hostWS, cli, false)
	pump(cli, hostWS, true)
}

func startSpyHost(t *testing.T, pin string) (*host.Server, *spyProxy, *httptest.Server) {
	t.Helper()
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: pin})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Shutdown() })
	spy := &spyProxy{target: "ws://127.0.0.1:" + strconv.Itoa(srv.Port()) + "/ws"}
	hs := httptest.NewServer(spy)
	t.Cleanup(hs.Close)
	return srv, spy, hs
}

func spyEndpoint(hs *httptest.Server) string {
	return strings.Replace(hs.URL, "http://", "ws://", 1) + "/ws"
}

// A gateway sees TLS records from the very first message, including during pairing.
func TestRelaySeesOnlyCiphertext(t *testing.T) {
	const pin = "SPY7SPY7"
	_, spy, hs := startSpyHost(t, pin)
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: spyEndpoint(hs), PIN: pin, Store: store, ForceTCP: true})
	if err != nil {
		t.Fatalf("connect through spy: %v", err)
	}
	if snap.Host.HostID == "" {
		t.Fatal("empty snapshot after sealed handshake")
	}
	_ = cli.RefreshState()
	_ = cli.RefreshState()
	time.Sleep(300 * time.Millisecond)
	_ = cli.Close()

	spy.mu.Lock()
	defer spy.mu.Unlock()
	if len(spy.seen) < 5 {
		t.Fatalf("expected the session to pass through the spy, saw %d messages", len(spy.seen))
	}
	if spy.text != 0 {
		t.Fatalf("%d plaintext WebSocket messages", spy.text)
	}
	for i, m := range spy.seen {
		for _, secret := range []string{pin, store.Identity().DeviceID, store.Identity().PublicKeyBase64(), snap.Host.HostID, `"snapshot"`, `"signature"`, `"apps"`} {
			if bytes.Contains(m, []byte(secret)) {
				t.Fatalf("message %d carries %q in the clear", i, secret)
			}
		}
	}
}

func TestWrongPairingCodeFailsSealed(t *testing.T) {
	_, _, hs := startSpyHost(t, "RIGHT234")
	store, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	_, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: spyEndpoint(hs), PIN: "WRONG234", Store: store})
	if !errors.Is(err, clientconn.ErrHandshakeSealed) {
		t.Fatalf("expected ErrHandshakeSealed, got %v", err)
	}
}

func TestClientRejectsWrongHost(t *testing.T) {
	_, _, hs := startSpyHost(t, "RIGHT234")
	store, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	_, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: spyEndpoint(hs), PIN: "RIGHT234", Store: store, ExpectedHostID: "0123456789abcdef",
	})
	if !errors.Is(err, securechan.ErrHostIDMismatch) {
		t.Fatalf("expected ErrHostIDMismatch, got %v", err)
	}
}

// A modified TLS record must fail before the client accepts a snapshot.
func TestClientRejectsModifiedTLS(t *testing.T) {
	_, spy, hs := startSpyHost(t, "RIGHT234")
	spy.tamper = func(_ int, data []byte) []byte {
		if len(data) > 5 {
			data[len(data)-1] ^= 1
		}
		return data
	}
	store, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	if cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: spyEndpoint(hs), PIN: "RIGHT234", Store: store}); err == nil {
		_ = cli.Close()
		t.Fatal("accepted modified TLS data")
	}
}

// An old client without a key-exchange key is refused with a clear error.
func TestHostRefusesUnencryptedClient(t *testing.T) {
	_, _, hs := startSpyHost(t, "RIGHT234")
	ws, _, err := websocket.DefaultDialer.Dial(spyEndpoint(hs), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	env, _ := protocol.NewEnvelope(protocol.MsgHello, "x", protocol.HelloRequest{DeviceID: "d", PublicKey: "p", Version: "1.0.0"})
	raw, _ := json.Marshal(env)
	_ = ws.WriteMessage(websocket.TextMessage, raw)
	_, reply, err := ws.ReadMessage()
	if err != nil || !strings.Contains(string(reply), "client_outdated") {
		t.Fatalf("expected client_outdated, got %q, %v", reply, err)
	}
}

// When a v2 host closes on the first TLS record, the client must never
// retry with a plaintext hello or the old key exchange.
func TestLegacyHostNeedsUpgrade(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		kind, _, err := ws.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage {
			t.Error("expected TLS")
		}
	}))
	defer srv.Close()
	store, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	if _, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: spyEndpoint(srv), Store: store, PIN: "123456"}); !errors.Is(err, securechan.ErrLegacy) {
		t.Fatalf("expected upgrade hint: %v", err)
	}
}
