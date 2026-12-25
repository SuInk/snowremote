package clientconn

import (
	"encoding/json"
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
		var env protocol.Envelope
		var hello protocol.HelloRequest
		if ws.ReadJSON(&env) != nil || json.Unmarshal(env.Payload, &hello) != nil {
			return
		}
		eph, _ := securechan.NewEphemeral()
		nonce, _ := auth.NewChallengeNonce()
		secret, ct, _ := securechan.Encapsulate(hello.PQKexPublicKey)
		me := id.Identity()
		tr := securechan.Transcript{ClientDeviceID: hello.DeviceID, ClientPublicKey: hello.PublicKey, ClientKex: hello.KexPublicKey,
			Nonce: nonce, HostPublicKey: me.PublicKeyBase64(), HostKex: eph.PublicBase64(), ClientPQKex: hello.PQKexPublicKey, HostPQCipher: ct}
		sec, _ := securechan.Derive(eph, hello.KexPublicKey, secret, tr, "", true)
		value, _ := securechan.NewCodeNonce()
		chal, _ := protocol.NewEnvelope(protocol.MsgHelloChallenge, "1", protocol.HelloChallenge{Nonce: nonce, Approval: true,
			CodeCommit: commit(tr, value), Host: protocol.HostInfo{HostID: me.DeviceID}, HostPublicKey: tr.HostPublicKey,
			KexPublicKey: tr.HostKex, PQCiphertext: ct, HostSignature: securechan.SignTranscript(me.PrivateKey, tr)})
		_ = ws.WriteJSON(chal)
		if _, _, err := ws.ReadMessage(); err != nil {
			return
		}
		code, _ := protocol.NewEnvelope(protocol.MsgHelloCode, "1", protocol.HelloCode{Nonce: reveal(value)})
		raw, _ := json.Marshal(code)
		_ = ws.WriteMessage(websocket.BinaryMessage, sec.Seal(securechan.KindText, raw))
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
