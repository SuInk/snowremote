package host_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/securechan"
)

// Another computer at the address of the one picked is refused, also when it would let this device in.
func TestAnotherComputerAtTheAddress(t *testing.T) {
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
	s, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.TrustUnasked(s.Identity().DeviceID, "iPhone", s.Identity().PublicKeyBase64()); err != nil {
		t.Fatal(err)
	}
	connect := func(id string) error {
		cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), Store: s, ForceTCP: true, ExpectedHostID: id})
		if err == nil {
			_ = cli.Close()
		}
		return err
	}
	if !securechan.IsHostID(srv.HostID()) || securechan.IsHostID("ts:leisure") || securechan.IsHostID("") {
		t.Fatal("IsHostID")
	}
	if err := connect(srv.HostID()); err != nil {
		t.Fatal(err)
	}
	if err := connect("0123456789abcdef"); !errors.Is(err, securechan.ErrHostIDMismatch) {
		t.Fatalf("another computer: %v", err)
	}
}
