package host_test

import (
	"encoding/json"
	"os"
	"path/filepath"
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

func TestMigratedGroupAccess(t *testing.T) {
	mac, phone, tablet := newStore(t), newStore(t), newStore(t)
	acct := newChain(t, "migration", mac)
	acct.add(signerOf(t, mac), phone)
	acct.add(signerOf(t, mac), tablet)
	records := acct.records()
	// Only the phone was enrolled before this host started asking for approval.
	raw, err := json.Marshal(map[string]any{"account_id": "migration", "records": records, "ask_after": records[1].Seq})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mac.Dir(), "account_chain.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	srv, ep := startTestHost(t, mac.Dir())
	srv.SetAccess(true, false)
	srv.SetAccountOnly(true)
	state := devicegroup.State{Connected: true}
	for i, store := range []*auth.Store{mac, phone, tablet} {
		id := store.Identity()
		state.Devices = append(state.Devices, devicegroup.Device{
			ID: id.DeviceID, Key: id.PublicKeyBase64(), Self: store == mac, Legacy: records[i].Hash(),
		})
	}
	srv.SetGroup(state, nil)
	if err := plain(ep, phone); err != nil {
		t.Fatalf("approved phone after migration: %v", err)
	}
	if err := plain(ep, tablet); !refused(err) {
		t.Errorf("expected approval for the later device, got %v", err)
	}
	srv.RemoveTrustedPeer(phone.Identity().DeviceID)
	srv.SetGroup(state, nil)
	if err := plain(ep, phone); !refused(err) {
		t.Errorf("expected refusal after local removal and a group refresh, got %v", err)
	}
}
