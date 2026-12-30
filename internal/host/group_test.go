package host_test

import (
	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/devicegroup"
	"anyremote/internal/host"
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestDeviceGroupRelay(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	db := filepath.Join(t.TempDir(), "groups.json")
	hub, err := devicegroup.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(hub)
	defer server.Close()
	defer cancel()
	t.Setenv("ANYREMOTE_GROUP_URL", server.URL)
	newDevice := func() (*devicegroup.Client, *auth.Store) {
		st, err := auth.LoadOrCreateStore(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		return devicegroup.New(st, "mac"), st
	}
	a, mac := newDevice()
	b, phone := newDevice()
	c, other := newDevice()
	hostSrv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: mac.Dir()})
	if err != nil {
		t.Fatal(err)
	}
	if err = hostSrv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer hostSrv.Shutdown()
	hostSrv.SetAccess(true, false)
	hostSrv.SetAccountOnly(true)
	a.SetHost(true, false)
	a.Accept = hostSrv.AcceptGroup
	a.Changed = hostSrv.SetGroup
	go a.Run(ctx)
	go b.Run(ctx)
	go c.Run(ctx)
	wait := func(condition func() bool) {
		t.Helper()
		until := time.Now().Add(5 * time.Second)
		for !condition() {
			if time.Now().After(until) {
				t.Fatalf("timeout: %+v %+v %+v", a.State(), b.State(), c.State())
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	pair := func(x, y *devicegroup.Client, n int) {
		t.Helper()
		x.Command("create", "")
		wait(func() bool { return len(x.State().Code) == 6 })
		code := x.State().Code
		y.Command("join", code)
		wait(func() bool { return len(x.State().Devices) == n && len(y.State().Devices) == n })
	}
	pair(a, b, 2)
	if len(devicegroup.New(mac, "mac").State().Devices) != 2 {
		t.Fatal("missing cached devices")
	}
	target := mac.Identity().DeviceID
	dial := func(st *auth.Store, ask bool) (*clientconn.Client, error) {
		cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Store: st, Endpoint: devicegroup.Endpoint(target), ExpectedHostID: target, AskApproval: ask})
		return cli, err
	}
	// Non-member device c cannot connect.
	if cli, err := dial(other, false); err == nil {
		cli.Close()
		t.Fatal("unpaired outsider granted control")
	}
	// Paired member b connects directly without needing a second approval dialog.
	cli, err := dial(phone, false)
	if err != nil {
		t.Fatal(err)
	}
	if cli.Route() != "relay" {
		t.Fatal(cli.Route())
	}
	defer cli.Close()
	a.Command("remove", phone.Identity().DeviceID)
	wait(func() bool {
		return len(b.State().Devices) == 0 && len(a.State().Devices) == 1 && len(hostSrv.TrustedPeers()) == 0
	})
	if _, err := dial(phone, false); err == nil {
		t.Fatal("removed phone can still dial")
	}
	if _, err := devicegroup.Open(db); err != nil {
		t.Fatal(err)
	}
}

// Devices paired via matching code into the device group or signed into the same account
// can connect directly without click-Allow; removing from both revokes access.
func TestOptionalAccountAndGroupAccess(t *testing.T) {
	mac, phone, member, stranger := newStore(t), newStore(t), newStore(t), newStore(t)
	srv, ep := startTestHost(t, mac.Dir())
	srv.SetAccess(true, false)
	srv.SetAccountOnly(true)
	device := func(st *auth.Store) devicegroup.Device {
		id := st.Identity()
		return devicegroup.Device{ID: id.DeviceID, Key: id.PublicKeyBase64(), Self: st == mac}
	}
	srv.SetGroup(devicegroup.State{Connected: true, Devices: []devicegroup.Device{device(mac), device(phone)}}, nil)
	if err := plain(ep, phone); err != nil {
		t.Fatalf("paired group device should connect directly: %v", err)
	}
	if plain(ep, stranger) == nil {
		t.Fatal("stranger without account or group granted access")
	}
	if plain(ep, member) == nil {
		t.Fatal("ungrouped member granted access before account sign-in")
	}
	acct := newChain(t, "optional", mac)
	acct.add(signerOf(t, mac), member)
	acct.add(signerOf(t, mac), phone)
	if err := srv.SetAccountChain("optional", acct.records()); err != nil {
		t.Fatal(err)
	}
	if err := plain(ep, member); err != nil {
		t.Fatal(err)
	}
	acct.remove(signerOf(t, phone), phone)
	if err := srv.SetAccountChain("optional", acct.records()); err != nil {
		t.Fatal(err)
	}
	srv.ClearAccountChain()
	if plain(ep, member) == nil {
		t.Fatal("account access became a permanent pairing")
	}
	if err := plain(ep, phone); err != nil {
		t.Fatalf("lost device group access after account sign-out: %v", err)
	}
	srv.SetGroup(devicegroup.State{Connected: true, Devices: []devicegroup.Device{device(mac)}}, []string{device(phone).ID})
	if plain(ep, phone) == nil {
		t.Fatal("group removal left access behind")
	}
}
