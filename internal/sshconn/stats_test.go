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

const fakeMac = "Darwin 27.0.0\n@@\nmini.local\n@@\n  4  3 93  1.33 1.55 1.61\n@@\n" +
	"Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages free: 10.\nPages wired down: 200.\nPages purgeable: 50.\n\"Translation faults\": 6076145385.\nAnonymous pages: 300.\nPages stored in compressor: 900.\nPages occupied by compressor: 100.\n@@\n" +
	"{ 1.33 1.55 1.61 }\n@@\n/dev/disk3s1s1   239362496  13337876   4038424    77%    /\n@@\n" +
	"lo0        16384 <Link#1>                      16220955     0 42884610911 16220955     0 42884610911     0\n" +
	"en0        1500  <Link#7>    02:00:00:00:00:01        2     0       2000        1     0       1000     0\n" +
	"en1*       1500  <Link#8>                            1     0         48        1     0         24     0\n" +
	"utun5      1500  <Link#30>                     225421506     0 262981996468 67751007     0 17409121313     0\n@@\n" +
	"1798264565\n{ sec = 1797695224, usec = 64983 } Sat Dec 19 23:47:04 2026\n@@\n" +
	"hw.logicalcpu: 10\nhw.memsize: 17179869184\nvm.swapusage: total = 6144.00M  used = 5609.50M  free = 534.50M  (encrypted)\n"

func TestParseMacStats(t *testing.T) {
	p := parseStats(fakeMac)
	if p.Linux || !p.Usage || p.Hostname != "mini.local" || p.Cores != 10 || p.macCPU != 7 {
		t.Fatalf("header/cpu: %+v %v", p.Stats, p.macCPU)
	}
	if p.MemTotal != 16<<30 || p.MemUsed != 550*16384 || p.SwapTotal != 6144<<20 || p.SwapUsed != 5609<<20+512<<10 {
		t.Fatalf("mem %+v", p.Stats)
	}
	if p.DiskTotal != 239362496*1024 || p.DiskUsed != (239362496-4038424)*1024 || p.Load1 != 1.33 || p.Load15 != 1.61 {
		t.Fatalf("disk/load %+v", p.Stats)
	}
	if p.RxTotal != 2048 || p.TxTotal != 1024 || p.Uptime != 569341 {
		t.Fatalf("net/uptime %+v", p.Stats)
	}
	// Another system: its name only.
	if p := parseStats("FreeBSD 14.1\n@@\nbsd\n@@\n@@\n@@\n@@\n@@\n@@\n"); p.Usage || p.Linux || p.Hostname != "bsd" {
		t.Fatalf("other %+v", p.Stats)
	}
}
