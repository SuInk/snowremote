package host_test

import (
	"testing"

	"anyremote/internal/auth"
	"anyremote/internal/devicegroup"
)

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
