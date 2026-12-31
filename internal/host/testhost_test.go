package host_test

import (
	"anyremote/internal/clientconn"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"anyremote/internal/host"
)

func startTestHost(t *testing.T, dir string) (*host.Server, string) {
	t.Helper()
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: dir, Advertise: false})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Shutdown() })
	return srv, fmt.Sprintf("127.0.0.1:%d", srv.Port())
}
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// refused reports a connection this computer turned away: it wants a code it doesn't have, or the
// device is on neither of its accounts.
func refused(err error) bool {
	return errors.Is(err, clientconn.ErrPINRequired) || (err != nil && strings.Contains(err.Error(), "同一账号"))
}
