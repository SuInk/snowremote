package conntrail

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"anyremote/internal/clientconn"
	"anyremote/internal/transport"
)

func same(s string) string { return s }

func refused(addr string) error {
	return &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP(addr), Port: 7890}, Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
}

// What goes with a feedback tells the ways and what came of them, and none of the addresses.
func TestReport(t *testing.T) {
	var tr Trail
	if tr.Report(same, false) != "" || tr.Waiting() != 0 {
		t.Fatal("nothing was tried yet")
	}
	lan, ts, relay := "192.168.1.20:7890", "100.101.102.103:7890", "https://relay.example.com/r/0123456789abcdef"
	tr.Saw("868772b08c70265a", "0.2.11")
	tr.Begin("868772b08c70265a")
	tr.NoAnswer([]string{lan, ts, relay}, 2*time.Second)
	tr.Tried(lan, 300*time.Millisecond, &clientconn.ErrPairingDenied{Reason: "Alice 的 MacBook 拒绝了"})
	tr.Tried(ts, 8*time.Second, fmt.Errorf("dial tcp %s: i/o timeout", ts))
	tr.Tried(relay, time.Second, fmt.Errorf(`relay wss://relay.example.com/r/0123456789abcdef said "Alice's Mac" is gone: %w`, io.ErrUnexpectedEOF))
	got := tr.Report(same, true)
	for _, want := range []string{"尚未连接", "尝试 1 次", "try=1 +", "duration=300ms", "candidates=3", "Tailscale：已启用", "SnowRemote：0.2.11", "- 局域网 + Tailscale + 中继 · 2.0 秒 · 无响应",
		"- 局域网 · 0.3 秒 · 远端拒绝连接", "- Tailscale · 8.0 秒 · 无响应", "- 中继 · 1.0 秒 · 出错 · ", "unexpected EOF"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	for _, private := range []string{"192.168", "100.101", "7890", "example.com", "0123456789abcdef", "868772b08c70265a", "Alice"} {
		if strings.Contains(got, private) {
			t.Errorf("%q is in:\n%s", private, got)
		}
	}
	if tr.Waiting() <= 0 {
		t.Error("it is still trying")
	}
}

func TestScrub(t *testing.T) {
	for _, msg := range []string{
		"dial tcp [fd7a:115c:a1e0::1234]:7890: something odd", "lookup alices-mac.local.: no such host", "lookup alices-mac.tail1234.ts.net on 10.0.0.1:53: server misbehaving",
		"open /Users/alice/Library/x.json: denied", "bad key 9f86d081884c7d65", "alice@example.com refused", "read tcp 10.1.2.3:55555->10.4.5.6:7890: odd", "fe80::1%en0: odd",
	} {
		got := scrub(msg)
		for _, private := range []string{"fd7a", "1234", "alice", "10.", "7890", "9f86", "example", "fe80", "en0"} {
			if strings.Contains(got, private) {
				t.Errorf("%q leaves %q", msg, got)
			}
		}
	}
	if got := scrub("websocket: close 1006 (abnormal closure): unexpected EOF"); got != "websocket: close 1006 (abnormal closure): unexpected EOF" {
		t.Errorf("harmless words became %q", got)
	}
}

// Trying again adds to the trail until it connects; another computer starts a new one.
func TestTriesFollowEachOther(t *testing.T) {
	var tr Trail
	tr.Lost("a", "192.168.1.2:7890", errors.New("websocket: close 1006 (abnormal closure): unexpected EOF"))
	for range 40 {
		tr.Begin("a")
		tr.Tried("192.168.1.2:7890", time.Second, refused("192.168.1.2"))
	}
	got := tr.Report(same, false)
	if !strings.Contains(got, "会话中途断开") || !strings.Contains(got, "尝试 40 次") || !strings.Contains(got, "…中间 29 步略去") || strings.Count(got, "\n- ") != keep {
		t.Fatalf("after 40 tries:\n%s", got)
	}
	tr.Connected("192.168.1.2:7890", "a", "0.2.12", time.Second)
	if got := tr.Report(same, false); !strings.HasPrefix(got, "已连接") || tr.Waiting() != 0 {
		t.Fatalf("connected:\n%s", got)
	}
	tr.Begin("c")
	tr.Tried("192.168.1.2:7890", time.Second, refused("192.168.1.2"))
	tr.last = tr.last.Add(-2 * apart)
	tr.since = tr.since.Add(-2 * apart)
	tr.Begin("c")
	if got := tr.Report(same, false); strings.Contains(got, "\n- ") || tr.Waiting() > apart {
		t.Fatalf("tried again much later:\n%s", got)
	}
	tr.Begin("b")
	if got := tr.Report(same, false); strings.Contains(got, "\n- ") || strings.Contains(got, "0.2.12") || !strings.Contains(got, "尝试 1 次") {
		t.Fatalf("another computer:\n%s", got)
	}
}

// What kind of network each end is on goes along, for a picture that can't go directly.
func TestReportOfTheDirectWay(t *testing.T) {
	var tr Trail
	tr.Begin("a")
	tr.Connected("100.101.102.103:7890", "a", "0.2.12", time.Second)
	if got := tr.Report(same, true); strings.Contains(got, "媒体直连") {
		t.Errorf("nothing is known of it yet:\n%s", got)
	}
	tr.Direct(transport.DirectReport{Failed: true, Here: transport.NATVaries, Known: true, There: transport.NATSame, Told: true})
	want := "媒体直连：未建立 · 本机网络：较难直连（对称 NAT） · 远端网络：易于直连（锥形 NAT）"
	if got := tr.Report(same, true); !strings.Contains(got, want) {
		t.Errorf("no %q in:\n%s", want, got)
	}
	tr.Lost("a", "100.101.102.103:7890", nil)
	if got := tr.Report(same, true); !strings.Contains(got, want) {
		t.Errorf("forgotten when the connection dropped:\n%s", got)
	}
	tr.Begin("b")
	if got := tr.Report(same, true); strings.Contains(got, "媒体直连") {
		t.Errorf("another computer's:\n%s", got)
	}
}
