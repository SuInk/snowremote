package host_test

import (
	"context"
	"fmt"
	"testing"

	"anyremote/internal/host"
)

func startHost(t *testing.T, ctx context.Context, pin string) (*host.Server, string) {
	t.Helper()
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: pin})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Shutdown() })
	return srv, fmt.Sprintf("127.0.0.1:%d", srv.Port())
}
