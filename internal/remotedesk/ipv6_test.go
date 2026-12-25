package remotedesk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"anyremote/internal/rdpconn"
	"anyremote/internal/sshconn"
	"anyremote/internal/sshconn/sshtest"
	"anyremote/internal/vncconn/vnctest"
)

// overIPv6 is a port on ::1 that leads to port on 127.0.0.1, where the test servers are.
func overIPv6(t *testing.T, port int) int {
	t.Helper()
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 here:", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			s, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
			if err != nil {
				_ = c.Close()
				continue
			}
			go func() { _, _ = io.Copy(s, c); _ = s.Close() }()
			go func() { _, _ = io.Copy(c, s); _ = c.Close() }()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

// An SSH, VNC or RDP server is reached at an IPv6 address, however it was typed.
func TestIPv6(t *testing.T) {
	sshSrv, err := sshtest.Start("pw", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sshSrv.Close()
	vncSrv, err := vnctest.Start("pw", 64, 48, [3]byte{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	defer vncSrv.Close()
	rdpSrv, err := rdpconn.StartTestServer("me", "pw", 640, 480)
	if err != nil {
		t.Fatal(err)
	}
	defer rdpSrv.Close()

	for kind, port := range map[string]int{
		sshconn.KindSSH: overIPv6(t, sshSrv.Port),
		sshconn.KindVNC: overIPv6(t, vncSrv.Port),
		sshconn.KindRDP: overIPv6(t, rdpSrv.Port),
	} {
		for _, typed := range []struct {
			addr string
			port int
		}{
			{"::1", port},
			{"[::1]", port},
			{fmt.Sprintf("[::1]:%d", port), sshconn.Host{Kind: kind}.DefaultPort()},
		} {
			t.Run(kind+" "+typed.addr, func(t *testing.T) {
				st, err := sshconn.Open(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				h, err := st.Save(sshconn.Host{Addr: typed.addr, Port: typed.port, User: "me", Auth: "password", Kind: kind})
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if kind == sshconn.KindSSH {
					_, err := st.Dial(ctx, h, sshconn.Options{Password: "pw"})
					var unknown *sshconn.UnknownHostError
					if !errors.As(err, &unknown) {
						t.Fatalf("first dial: %v", err)
					}
					s, err := st.Dial(ctx, h, sshconn.Options{Password: "pw", Trust: unknown.Fingerprint})
					if err != nil {
						t.Fatal(err)
					}
					_ = s.Close()
					return
				}
				s, err := Dial(ctx, h, "pw", Options{Width: 640, Height: 480})
				if err != nil {
					t.Fatal(err)
				}
				_ = s.Close()
			})
		}
	}
}
