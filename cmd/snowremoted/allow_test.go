package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"anyremote/internal/host"
)

func TestAllowFromTheShell(t *testing.T) {
	dir := t.TempDir()
	at := []string{"-config-dir", dir}
	if answerCommand(true, append(at, "1234")) == 0 {
		t.Fatal("allowed with nobody asking")
	}
	ask := approver(dir)
	start := func(ctx context.Context) chan bool {
		got := make(chan bool, 1)
		go func() {
			got <- ask(ctx, host.PairingRequest{DeviceID: "d1", DeviceName: "Lei's\x1b[2J iPhone", Code: "1234"})
		}()
		for i := 0; ; i++ {
			if _, err := os.Stat(filepath.Join(dir, askFile)); err == nil {
				return got
			}
			if i > 200 {
				t.Fatal("never asked")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	got := start(context.Background())
	if answerCommand(true, append(at, "9999")) == 0 || answerCommand(true, at) == 0 {
		t.Fatal("allowed without the right code")
	}
	if answerCommand(true, append(at, "1234")) != 0 || !<-got {
		t.Fatal("not allowed with the right code")
	}
	got = start(context.Background())
	if answerCommand(false, at) != 0 || <-got {
		t.Fatal("not refused")
	}
	// An answer nobody asked for, or left from before, counts for nothing.
	if err := writeJSON(filepath.Join(dir, answerFile), pendingAnswer{DeviceID: "d1", Code: "1234", Allow: true}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if <-start(ctx) {
		t.Fatal("an old answer let it in")
	}
	if n := plainName("a\x1b[2J\nb"); n != "a [2J b" {
		t.Errorf("name %q", n)
	}
}
