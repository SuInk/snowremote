package host_test

import (
	"os"
	"path/filepath"
	"testing"

	"anyremote/internal/auth"
	"anyremote/internal/devicegroup"
)

func TestEmbeddedOfflineAccount(t *testing.T) {
	for _, scenario := range []string{"chain", "saved grant", "wrong account", "wrong host", "corrupt chain", "revoked"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			self, err := auth.LoadOrCreateStore(dir, "")
			if err != nil {
				t.Fatal(err)
			}
			phone, stranger := newStore(t), newStore(t)
			chain := newChain(t, "sample", self)
			chain.add(signerOf(t, self), phone)
			self.KeepAccess()
			if err := self.SetAccountChain("sample", chain.records()); err != nil {
				t.Fatal(err)
			}
			id := phone.Identity()
			if scenario != "chain" {
				self.RememberAccountPeer(id.DeviceID, "phone", id.PublicKeyBase64())
			}
			account, device := "sample", self.Identity().DeviceID
			switch scenario {
			case "saved grant":
				self.LoseAccountChain()
			case "wrong account":
				account = "different"
			case "wrong host":
				device = stranger.Identity().DeviceID
			case "corrupt chain":
				if err := os.WriteFile(filepath.Join(dir, "account_chain.json"), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "revoked":
				chain.remove(signerOf(t, self), phone)
				if err := self.SetAccountChain("sample", chain.records()); err != nil {
					t.Fatal(err)
				}
				self.LoseAccountChain()
			}
			srv, ep := startTestHost(t, dir)
			srv.SetAccountOnly(true)
			srv.SetGroup(devicegroup.State{}, nil)
			if plain(ep, phone) == nil {
				t.Fatal("used a cached grant without a restored session")
			}
			srv.RestoreAccountAccess(account, device)
			if plain(ep, stranger) == nil {
				t.Fatal("unknown key accepted")
			}
			err = plain(ep, phone)
			want := scenario == "chain" || scenario == "saved grant"
			if (err == nil) != want {
				t.Fatalf("want access %v, got %v", want, err)
			}
			srv.ClearAccountChain()
			if plain(ep, phone) == nil {
				t.Fatal("local sign-out left account access enabled")
			}
		})
	}
}

func TestAccountRelayCandidatesWithoutGroup(t *testing.T) {
	desk, phone, other := newStore(t), newStore(t), newStore(t)
	c := newChain(t, "sample", desk)
	c.add(signerOf(t, desk), phone)
	if err := phone.SetAccountChain("sample", c.records()); err != nil {
		t.Fatal(err)
	}
	g := devicegroup.New(phone, "ios")
	id := desk.Identity().DeviceID
	check := func(want bool) {
		t.Helper()
		routes := g.WithRelay(nil, id)
		if (len(routes) == 1 && devicegroup.Target(routes[0]) == id) != want {
			t.Fatalf("want relay %v, got %d candidates", want, len(routes))
		}
		if len(g.State().Devices) != 0 || len(g.WithRelay(nil, other.Identity().DeviceID)) != 0 || len(g.WithRelay(nil, phone.Identity().DeviceID)) != 0 {
			t.Fatal("relay expanded membership")
		}
	}
	check(false)
	g.SetAccount("other")
	check(false)
	g.SetAccount("sample")
	check(true)
	g.SetAccount("")
	check(false)
	g.SetAccount("sample")
	c.remove(signerOf(t, desk), desk)
	if err := phone.SetAccountChain("sample", c.records()); err != nil {
		t.Fatal(err)
	}
	check(false)
}
