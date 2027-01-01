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
		&clientconn.ErrPairingDenied{Code: protocol.DenyReasonHostUpgrade, Reason: "远端电脑上的 SnowRemote 版本过旧，请先更新后再重新连接"}: ErrCodeUpgradeRequired,
		clientconn.ErrSelfConnect:      ErrCodeSelf,
		clientconn.ErrHostDisconnected: ErrCodeHostDisconnected,
		clientconn.ErrPINRequired:      ErrCodeNotOnAccount,
		&clientconn.ErrPairingDenied{Code: protocol.DenyReasonRejected, Reason: "x"}:                        ErrCodeDenied,
		&clientconn.ErrAuthFailed{Code: protocol.DenyReasonApprovalRequired, Message: "请登录同一账号"}:            ErrCodeNotOnAccount,
		errors.New("dial tcp: no route to host"):                                                            ErrCodeNetwork,
	}
	for err, want := range cases {
		if code, _, msg, _ := classify(err); code != want || msg == "" {
			t.Errorf("classify(%v) = %q %q, want %q", err, code, msg, want)
		}
	}
}

func TestConnectionUpdateTarget(t *testing.T) {
	for _, tc := range []struct {
		err                  error
		code, detail, target string
	}{
		{securechan.ErrLegacy, ErrCodeUpgradeRequired, "", UpdateTargetHost},
		{&clientconn.ErrPairingDenied{Code: protocol.DenyReasonHostUpgrade, Reason: "远端电脑上的 SnowRemote 版本过旧，请先更新后再重新连接"}, ErrCodeUpgradeRequired, "", UpdateTargetHost},
		{&clientconn.ErrPairingDenied{Code: protocol.DenyReasonClientUpgrade, Reason: "这台设备上的 SnowRemote 版本过旧，请先更新后再重新连接"}, ErrCodeUpgradeRequired, "", UpdateTargetClient},
		{clientconn.ErrHandshakeSealed, ErrCodeDenied, ErrDetailVerifyFailed, ""},
		{&clientconn.ErrPairingDenied{Code: protocol.DenyReasonVerifyFailed}, ErrCodeDenied, ErrDetailVerifyFailed, ""},
		{clientconn.ErrPINRequired, ErrCodeNotOnAccount, ErrDetailApprovalRequired, ""},
		{&clientconn.ErrPairingDenied{Code: protocol.DenyReasonApprovalRequired}, ErrCodeDenied, ErrDetailApprovalRequired, ""},
		{&clientconn.ErrPairingDenied{Code: protocol.DenyReasonTimeout, Reason: "等待电脑端确认超时"}, ErrCodeDenied, ErrDetailApprovalTimeout, ""},
		{&clientconn.ErrAuthFailed{Code: protocol.DenyReasonApprovalRequired, Message: "请登录同一账号"}, ErrCodeNotOnAccount, ErrDetailApprovalRequired, ""},
		{securechan.ErrHostIDMismatch, ErrCodeWrongHost, "", ""},
		{errors.New("dial tcp: connection refused"), ErrCodeNetwork, ErrDetailAppNotRunning, ""},
		{errors.New("i/o timeout"), ErrCodeNetwork, ErrDetailUnreachable, ""},
	} {
		code, detail, msg, target := classify(tc.err)
		if code != tc.code || detail != tc.detail || target != tc.target || strings.Contains(msg, "配对码") || strings.Contains(msg, "匹配码") {
			t.Errorf("%v: got %q %q %q %q, want %q %q %q", tc.err, code, detail, msg, target, tc.code, tc.detail, tc.target)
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
