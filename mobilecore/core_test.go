package mobilecore

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

type recorder struct {
	mu         sync.Mutex
	events     []string
	states     []StateEvent
	onSnapshot func(protocol.StateSnapshot)
	onUnlock   func(UnlockEvent)
}

func (r *recorder) OnEvent(kind, payload string) {
	r.mu.Lock()
	r.events = append(r.events, kind)
	if kind == EventState {
		var s StateEvent
		_ = json.Unmarshal([]byte(payload), &s)
		r.states = append(r.states, s)
	}
	fn, un := r.onSnapshot, r.onUnlock
	r.mu.Unlock()
	if kind == EventUnlock && un != nil {
		var e UnlockEvent
		if json.Unmarshal([]byte(payload), &e) == nil {
			un(e)
		}
	}
	if kind == EventSnapshot && fn != nil {
		var s protocol.StateSnapshot
		if json.Unmarshal([]byte(payload), &s) == nil {
			fn(s)
		}
	}
}

func (r *recorder) last() StateEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.states) == 0 {
		return StateEvent{}
	}
	return r.states[len(r.states)-1]
}

func TestLinks(t *testing.T) {
	link := "anyremote://pair?host=192.168.1.2:7890,100.64.0.2:7890&id=abc&name=Mac&code=7KQXM29F&relay=wss://relay.example.dev"
	if !IsPairingLink(link) {
		t.Fatal("pairing link not recognized")
	}
	if IsPairingLink("https://example.com") {
		t.Fatal("web link taken for a pairing link")
	}
	got := LinkEndpoints(link)
	want := "192.168.1.2:7890,100.64.0.2:7890," + clientconn.FormatRelayEndpoint("wss://relay.example.dev", "abc")
	if got != want {
		t.Fatalf("LinkEndpoints = %q, want %q", got, want)
	}
}

func TestClassify(t *testing.T) {
	cases := map[error]string{
		clientconn.ErrSelfConnect:         ErrCodeSelf,
		clientconn.ErrPINRequired:         ErrCodePINRequired,
		clientconn.ErrHandshakeSealed:     ErrCodePINWrong,
		errors.New("invalid pairing PIN"): ErrCodePINWrong,
		errors.New("dial tcp: no route"):  ErrCodeNetwork,
	}
	for err, want := range cases {
		if code, msg := classify(err); code != want || msg == "" {
			t.Errorf("classify(%v) = %q %q, want %q", err, code, msg, want)
		}
	}
}

func TestConnectFailsAndDisconnectGoesIdle(t *testing.T) {
	r := &recorder{}
	c, err := NewCore(t.TempDir(), "iPhone", r)
	if err != nil {
		t.Fatal(err)
	}
	if c.DeviceID() == "" {
		t.Fatal("no device ID")
	}
	c.Connect("127.0.0.1:1", "") // nothing listens there
	deadline := time.Now().Add(10 * time.Second)
	for r.last().Phase != PhaseFailed && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if s := r.last(); s.Phase != PhaseFailed || s.ErrorCode != ErrCodeNetwork {
		t.Fatalf("state = %+v, want failed/network", s)
	}
	c.Disconnect()
	if s := r.last(); s.Phase != PhaseIdle {
		t.Fatalf("state after Disconnect = %+v, want idle", s)
	}
}

func TestForwardPortNeedsAConnection(t *testing.T) {
	c, err := NewCore(t.TempDir(), "iPhone", nil)
	if err != nil {
		t.Fatal(err)
	}
	var r ForwardResult
	if err := json.Unmarshal([]byte(c.ForwardPort(3000)), &r); err != nil || r.Error == "" || r.LocalPort != 0 {
		t.Fatalf("forward while disconnected: %+v %v", r, err)
	}
	if err := json.Unmarshal([]byte(c.ForwardPort(70000)), &r); err != nil || r.Error == "" {
		t.Fatalf("bad port: %+v %v", r, err)
	}
	if got := c.ForwardsJSON(); got != "[]" {
		t.Fatalf("forwards: %s", got)
	}
}
