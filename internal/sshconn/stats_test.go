package sshconn

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const fakeProc = "Linux 6.1.0\n@@\nbox\n@@\ncpu  100 0 100 800 0 0 0 0 0 0\ncpu0 50 0 50 400 0 0 0 0\ncpu1 50 0 50 400 0 0 0 0\n@@\nMemTotal: 1000 kB\nMemFree: 100 kB\nMemAvailable: 400 kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\n@@\n0.50 0.40 0.30 1/100 42\n@@\n/dev/sda1 1000 250 750 25% /\n@@\nInter-|\n face |bytes\n    lo: 999 0 0 0 0 0 0 0 999 0 0 0 0 0 0 0\n  eth0: 2048 0 0 0 0 0 0 0 1024 0 0 0 0 0 0 0\n@@\n3600.5 100\n"

func TestParseStats(t *testing.T) {
	p := parseStats(fakeProc)
	if !p.Linux || p.Hostname != "box" || p.Cores != 2 || p.cpuAll != 1000 || p.cpuIdle != 800 {
		t.Fatalf("header/cpu: %+v %d %d", p.Stats, p.cpuIdle, p.cpuAll)
	}
	if p.MemTotal != 1000*1024 || p.MemUsed != 600*1024 || p.DiskUsed != 250*1024 || p.Load5 != 0.4 {
		t.Fatalf("mem/disk/load %+v", p.Stats)
	}
	if p.RxTotal != 2048 || p.TxTotal != 1024 || p.Uptime != 3600.5 {
		t.Fatalf("net/uptime %+v", p.Stats)
	}
}

// Stats run beside the open shell, on its connection.
func TestSessionStats(t *testing.T) {
	st, _ := Open(t.TempDir())
	srv := startServer(t, "pw", nil)
	srv.Exec = fakeProc
	h, _ := st.Save(Host{Addr: srv.Addr, Port: srv.Port, User: "me", Auth: "password"})
	_, err := st.Dial(context.Background(), h, Options{Password: "pw"})
	var unknown *UnknownHostError
	if !errors.As(err, &unknown) {
		t.Fatal(err)
	}
	sess, err := st.Dial(context.Background(), h, Options{Password: "pw", Trust: unknown.Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	s := sess.Stats()
	if !s.OK || s.CPU != -1 || s.Hostname != "box" {
		t.Fatalf("first %+v", s)
	}
	time.Sleep(20 * time.Millisecond)
	if s = sess.Stats(); !s.OK || s.RxRate != 0 {
		t.Fatalf("second %+v", s) // same counters: no traffic
	}
	readUntil(t, sess, "welcome") // the shell still works
	sess.Close()
	if s = sess.Stats(); s.OK || !strings.Contains(s.Error, "断开") {
		t.Fatalf("after close %+v", s)
	}
}
