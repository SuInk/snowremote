package mobilecore

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

type offerListener struct{ offers chan protocol.FileOffer }

func (l *offerListener) OnEvent(kind, payload string) {
	var o protocol.FileOffer
	if kind == EventFileOffer && json.Unmarshal([]byte(payload), &o) == nil {
		l.offers <- o
	}
}

// A computer that isn't on the phone's account can't put files on it, and is told why.
func TestNoFilesFromAnotherAccount(t *testing.T) {
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	l := &offerListener{offers: make(chan protocol.FileOffer, 1)}
	c, err := NewCore(t.TempDir(), "iPhone", l)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Disconnect()
	srv.SetLANAsking(true)
	srv.SetPairingApprover(func(context.Context, host.PairingRequest) bool { return true })
	c.SetAskToConnect(true)
	c.Connect(fmt.Sprintf("127.0.0.1:%d", srv.Port()))
	for end := time.Now().Add(20 * time.Second); srv.CanSendTo(c.DeviceID()) != nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not connected")
		}
	}
	src := filepath.Join(t.TempDir(), "a.txt")
	_ = os.WriteFile(src, []byte("hi"), 0o600)
	done := make(chan error, 1)
	go func() { done <- srv.SendFile(context.Background(), c.DeviceID(), src) }()
	var o protocol.FileOffer
	select {
	case o = <-l.offers:
	case <-time.After(5 * time.Second):
		t.Fatal("nothing offered")
	}
	dir := filepath.Join(t.TempDir(), "in")
	if _, err := c.TakeOffer(o.ID, o.Path, o.Name, dir); err == nil {
		t.Fatal("taken")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("something was saved: %v", left)
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "已关联电脑") {
			t.Fatalf("the computer was told %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the computer wasn't told")
	}
}
