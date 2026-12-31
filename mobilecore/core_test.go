package mobilecore

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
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

func TestClassify(t *testing.T) {
	cases := map[error]string{
		securechan.ErrLegacy: ErrCodeUpgradeRequired,
		&clientconn.ErrPairingDenied{Reason: "那台电脑上的 SnowRemote 太旧，请先更新它，再重新连接"}: ErrCodeUpgradeRequired,
		clientconn.ErrSelfConnect:                 ErrCodeSelf,
		clientconn.ErrHostDisconnected:            ErrCodeHostDisconnected,
		clientconn.ErrPINRequired:                 ErrCodeNotOnAccount,
		&clientconn.ErrPairingDenied{Reason: "x"}: ErrCodeDenied,
		errors.New("这台电脑只让同一账号的设备连接"):             ErrCodeNotOnAccount,
		errors.New("dial tcp: no route"):          ErrCodeNetwork,
	}
	for err, want := range cases {
		if code, msg, _ := classify(err); code != want || msg == "" {
			t.Errorf("classify(%v) = %q %q, want %q", err, code, msg, want)
		}
	}
}

func TestConnectionUpdateTarget(t *testing.T) {
	for _, tc := range []struct {
		err          error
		code, target string
	}{
		{securechan.ErrLegacy, ErrCodeUpgradeRequired, "host"},
		{&clientconn.ErrPairingDenied{Reason: "那台电脑上的 SnowRemote 太旧，请先更新它，再重新连接"}, ErrCodeUpgradeRequired, "host"},
		{&clientconn.ErrPairingDenied{Reason: "这台设备上的 SnowRemote 太旧，请先更新它，再重新连接"}, ErrCodeUpgradeRequired, "client"},
		{&clientconn.ErrPairingDenied{Reason: "AnyRemote 太旧，请先更新再连接。"}, ErrCodeUpgradeRequired, "client"},
		{clientconn.ErrHandshakeSealed, ErrCodeDenied, ""},
		{clientconn.ErrPINRequired, ErrCodeNotOnAccount, ""},
		{&clientconn.ErrPairingDenied{Reason: "这台电脑现在不能确认，请改用配对码"}, ErrCodeDenied, ""},
		{errors.New("请登录同一账号，或使用匹配码关联设备"), ErrCodeNotOnAccount, ""},
		{securechan.ErrHostIDMismatch, ErrCodeWrongHost, ""},
		{errors.New("i/o timeout"), ErrCodeNetwork, ""},
	} {
		code, msg, target := classify(tc.err)
		if code != tc.code || target != tc.target || strings.Contains(msg, "配对码") || strings.Contains(msg, "匹配码") {
			t.Errorf("%v: got %q %q %q, want %q %q", tc.err, code, msg, target, tc.code, tc.target)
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
	c.Connect("127.0.0.1:1") // nothing listens there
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

// trustOn has a test host trust the core's device, as one on its account would: the core itself sends
// no pairing code.
func trustOn(t *testing.T, c *Core, endpoint, code string) {
	t.Helper()
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: endpoint, PIN: code, Store: c.store, ForceTCP: true})
	if err != nil {
		t.Fatalf("trust %s: %v", endpoint, err)
	}
	_ = cli.Close()
}

func TestUntriedPrefersOverlay(t *testing.T) {
	isTS := func(ep string) bool { return strings.HasPrefix(ep, "100.") }
	if got := untried([]string{"192.168.3.75:7890", "100.126.190.86:7890"}, isTS); got != "100.126.190.86:7890" {
		t.Fatalf("away from home: got %s, want the Tailscale address", got)
	}
	if got := untried([]string{"192.168.3.75:7890", "10.0.0.2:7890"}, isTS); got != "192.168.3.75:7890" {
		t.Fatalf("no Tailscale address: got %s, want the first", got)
	}
}
