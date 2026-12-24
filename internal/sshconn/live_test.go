//go:build live

package sshconn_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"anyremote/internal/sshconn"
)

// TestLiveMiku connects to miku over SSH, runs a command, resizes the terminal,
// and reads server stats twice (so CPU shows a rate). Skip with -short.
//
// Run: go test ./internal/sshconn -tags live -run TestLiveMiku -v -timeout 30s
func TestLiveMiku(t *testing.T) {
	dir := t.TempDir()
	store, err := sshconn.Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	host := sshconn.Host{
		Name: "miku",
		Addr: "100.65.190.41",
		User: "miku",
		Auth: "key",
	}
	host, err = store.Save(host)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// --- Dial: first attempt gets the host fingerprint, second trusts it ---
	var trust string
	sess, err := store.Dial(ctx, host, sshconn.Options{
		Cols:     120,
		Rows:     40,
		UserKeys: true,
	})
	if unk := (*sshconn.UnknownHostError)(nil); errors.As(err, &unk) {
		t.Logf("first connect: trusting fingerprint %s", unk.Fingerprint)
		trust = unk.Fingerprint
		sess, err = store.Dial(ctx, host, sshconn.Options{
			Cols:     120,
			Rows:     40,
			UserKeys: true,
			Trust:    trust,
		})
	}
	if err != nil {
		t.Fatalf("Dial miku: %v", err)
	}
	defer sess.Close()
	t.Log("connected to miku")

	// --- Terminal I/O: run a command and read its output ---
	_, err = sess.Write([]byte("echo HELLO_FROM_TEST\n"))
	if err != nil {
		t.Fatalf("write: %v", err)
	}

	buf := make([]byte, 4096)
	deadline := time.After(5 * time.Second)
	var got strings.Builder
	for {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for HELLO_FROM_TEST, got so far: %s", got.String())
		default:
		}
		n, err := sess.Read(buf)
		if n > 0 {
			got.Write(buf[:n])
			if strings.Contains(got.String(), "HELLO_FROM_TEST") {
				t.Log("terminal I/O OK: saw HELLO_FROM_TEST")
				break
			}
			continue
		}
		if err != nil {
			t.Fatalf("read: %v (got: %s)", err, got.String())
		}
	}

	// --- Resize ---
	if err := sess.Resize(80, 24); err != nil {
		t.Fatalf("resize: %v", err)
	}
	t.Log("resize OK")

	// --- Stats: two samples so CPU has a rate ---
	s1 := sess.Stats()
	if !s1.OK {
		t.Fatalf("stats 1 failed: %s", s1.Error)
	}
	b, _ := json.MarshalIndent(s1, "", "  ")
	t.Logf("stats sample 1:\n%s", b)

	if s1.Hostname == "" {
		t.Error("stats: no hostname")
	}

	time.Sleep(1500 * time.Millisecond)

	s2 := sess.Stats()
	if !s2.OK {
		t.Fatalf("stats 2 failed: %s", s2.Error)
	}
	b, _ = json.MarshalIndent(s2, "", "  ")
	t.Logf("stats sample 2:\n%s", b)

	if s2.Linux && s2.CPU < 0 {
		t.Error("stats: CPU still -1 after two samples on Linux")
	}
	if !s2.Linux {
		t.Log("stats: non-Linux host, CPU/mem/net from /proc not available (expected)")
	}

	fmt.Printf("miku: %s, %d cores, CPU %.0f%%, mem %s/%s, disk %s/%s, up %.0fs\n",
		s2.Hostname, s2.Cores, s2.CPU,
		sshconn.Bytes(float64(s2.MemUsed)), sshconn.Bytes(float64(s2.MemTotal)),
		sshconn.Bytes(float64(s2.DiskUsed)), sshconn.Bytes(float64(s2.DiskTotal)),
		s2.Uptime)
}
