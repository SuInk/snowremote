package mobilecore

import (
	"crypto/ed25519"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"anyremote/internal/devicechain"
	"anyremote/internal/testutil/legacychain"
)

type nopListener struct{}

func (nopListener) OnEvent(string, string) {}

func TestAccountChainAPI(t *testing.T) {
	c, err := NewCore(t.TempDir(), "iPhone", nopListener{})
	if err != nil {
		t.Fatal(err)
	}
	if c.AccountChainJSON() != "" {
		t.Fatal("chain before any was set")
	}
	_, macKey, _ := ed25519.GenerateKey(nil)
	mac, _ := devicechain.DeviceSigner(macKey)
	me, _ := devicechain.DeviceSigner(c.store.Identity().PrivateKey)
	rec := legacychain.Signer()
	st := devicechain.NewState("acct")
	var recs []devicechain.Record
	mk, rk, pk := mac.Keys(), rec.Keys(), me.Keys()
	for _, r := range []devicechain.Record{
		{Op: devicechain.OpGenesis, DeviceID: mac.ID, DeviceName: "Mac", Platform: "mac", DeviceKeys: &mk, Recovery: &rk},
		{Op: devicechain.OpAdd, DeviceID: me.ID, DeviceName: "iPhone", Platform: "ios", DeviceKeys: &pk},
	} {
		r, _ = st.Next(mac, r, time.Now().Unix())
		if err := st.Apply(r); err != nil {
			t.Fatal(err)
		}
		recs = append(recs, r)
	}
	bare, _ := json.Marshal(recs)
	wrapped, _ := json.Marshal(map[string]any{"records": recs})

	if err := c.SetAccountChain("acct", string(bare[:len(bare)/2])); err == nil {
		t.Fatal("took broken JSON")
	}
	if err := c.SetAccountChain("acct", string(bare)); err != nil {
		t.Fatalf("bare records: %v", err)
	}
	if err := c.SetAccountChain("acct", string(wrapped)); err != nil {
		t.Fatalf("GET /v1/chain answer: %v", err)
	}
	var info AccountChainInfo
	if err := json.Unmarshal([]byte(c.AccountChainJSON()), &info); err != nil || info.AccountID != "acct" || info.Seq != 2 || len(info.Devices) != 2 {
		t.Fatalf("AccountChainJSON: %+v %v", info, err)
	}
	for _, d := range info.Devices {
		if d.IsSelf != (d.DeviceID == me.ID) {
			t.Fatalf("is_self wrong: %+v", d)
		}
	}
	if err := c.SetAccountChain("acct", string(bare[:strings.LastIndex(string(bare), ",{")])+"]"); err != nil {
		// Only the genesis: this phone isn't on it.
		if !strings.Contains(err.Error(), "设备列表") {
			t.Fatalf("unexpected error: %v", err)
		}
	} else {
		t.Fatal("took a chain without this phone")
	}
	c.ClearAccountChain()
	if c.AccountChainJSON() != "" {
		t.Fatal("chain after clearing")
	}
}
