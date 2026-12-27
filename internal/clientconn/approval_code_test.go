package clientconn

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"

	"anyremote/internal/auth"
	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
)

// fakeHost answers a hello as a computer that will ask its person. commit makes what it commits to out of
// its value; reveal is the value it gives after learning the device's.
func fakeHost(t *testing.T, commit func(securechan.Transcript, string) string, reveal func(string) string) string {
	id, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		me := id.Identity()
		sec, err := securechan.Server(ws, me, clientWriteTimeout)
		if err != nil {
			return
		}
		if _, err := sec.ReadHandshake(); err != nil {
			return
		}
		tr := sec.Binding
		value, _ := securechan.NewCodeNonce()
		chal, _ := protocol.NewEnvelope(protocol.MsgHelloChallenge, "1", protocol.HelloChallenge{
			Approval: true, CodeCommit: commit(tr, value), Host: protocol.HostInfo{HostID: me.DeviceID}, HostPublicKey: me.PublicKeyBase64()})
		if writeJSONEnvelope(sec, chal) != nil {
			return
		}
		if _, err := sec.ReadHandshake(); err != nil {
			return
		}
		code, _ := protocol.NewEnvelope(protocol.MsgHelloCode, "1", protocol.HelloCode{Nonce: reveal(value)})
		_ = writeJSONEnvelope(sec, code)
		// Closing now: nobody answers here, and the device would wait for a person.
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

// A computer that doesn't commit to its part of the code, or changes it afterwards, gets no code shown.
func TestApprovalCodeCheating(t *testing.T) {
	honest := func(tr securechan.Transcript, v string) string { c, _ := securechan.CodeCommit(tr, v); return c }
	same := func(v string) string { return v }
	for name, c := range map[string]struct {
		ep    string
		shown bool
	}{
		"honest":        {fakeHost(t, honest, same), true},
		"no commitment": {fakeHost(t, func(securechan.Transcript, string) string { return "" }, same), false},
		"changed":       {fakeHost(t, honest, func(string) string { v, _ := securechan.NewCodeNonce(); return v }), false},
	} {
		s, err := auth.LoadOrCreateStore(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		shown := ""
		_, _, err = Connect(ConnectOptions{Endpoint: c.ep, Store: s, ForceTCP: true, AskApproval: true,
			OnApproval: func(code string, _ protocol.HostInfo) { shown = code }})
		var denied *ErrPairingDenied
		if (shown != "") != c.shown || !c.shown && !errors.As(err, &denied) {
			t.Errorf("%s: shown %q, %v", name, shown, err)
		}
	}
}

func TestUnknownHostCannotSkipPIN(t *testing.T) {
	ep := fakeHost(t, func(tr securechan.Transcript, nonce string) string {
		c, _ := securechan.CodeCommit(tr, nonce)
		return c
	}, func(s string) string { return s })
	s, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = Connect(ConnectOptions{Endpoint: ep, Store: s, PIN: "123456"})
	if !errors.Is(err, ErrHandshakeSealed) {
		t.Fatalf("expected pairing refusal, got %v", err)
	}
}
