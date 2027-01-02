package auth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"anyremote/internal/devicechain"
	"anyremote/internal/testutil/legacychain"
)

func chainFor(t *testing.T, acct string, devs ...*Store) []devicechain.Record {
	t.Helper()
	rec := legacychain.Signer()
	st := devicechain.NewState(acct)
	var recs []devicechain.Record
	first, _ := devicechain.DeviceSigner(devs[0].Identity().PrivateKey)
	for i, d := range devs {
		s, _ := devicechain.DeviceSigner(d.Identity().PrivateKey)
		k := s.Keys()
		r := devicechain.Record{Op: devicechain.OpAdd, DeviceID: s.ID, DeviceKeys: &k}
		if i == 0 {
			rk := rec.Keys()
			r.Op, r.Recovery = devicechain.OpGenesis, &rk
		}
		r, err := st.Next(first, r, time.Now().Unix())
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Apply(r); err != nil {
			t.Fatal(err)
		}
		recs = append(recs, r)
	}
	return recs
}

func TestAccountChainStore(t *testing.T) {
	dir := t.TempDir()
	host, _ := LoadOrCreateStore(dir, "")
	host.KeepAccess()
	phone, _ := LoadOrCreateStore(t.TempDir(), "")
	other, _ := LoadOrCreateStore(t.TempDir(), "")
	pk := phone.Identity().PublicKeyBase64()

	if err := other.SetAccountChain("a", chainFor(t, "a", host, phone)); err != ErrNotOnChain {
		t.Fatalf("a chain without this device: %v", err)
	}
	recs := chainFor(t, "a", host, phone)
	if err := host.SetAccountChain("a", recs); err != nil {
		t.Fatal(err)
	}
	if !host.IsTrusted(phone.Identity().DeviceID, pk) || !host.IsAccountPeer(phone.Identity().DeviceID, pk) {
		t.Fatal("phone on the chain not trusted")
	}
	if host.IsTrusted(phone.Identity().DeviceID, other.Identity().PublicKeyBase64()) {
		t.Fatal("trusted the phone's ID with another key")
	}
	// A fork of the same account (another genesis) is refused.
	if err := host.SetAccountChain("a", chainFor(t, "a", host, phone, other)); err == nil {
		t.Fatal("took a forked chain")
	}
	if seq, _ := host.AccountChainHead(); seq != 2 || len(host.AccountChainTail(1)) != 1 || host.AccountChainTail(2) != nil {
		t.Fatalf("head/tail: %d", seq)
	}

	// Kept across restarts; a chain edited on disk is ignored.
	again, _ := LoadOrCreateStore(dir, "")
	again.KeepAccess()
	if !again.IsTrusted(phone.Identity().DeviceID, pk) {
		t.Fatal("chain not kept")
	}
	path := filepath.Join(dir, chainFile)
	raw, _ := os.ReadFile(path)
	_ = os.WriteFile(path, []byte(strings.Replace(string(raw), `"seq":2`, `"seq":3`, 1)), 0o600)
	tampered, _ := LoadOrCreateStore(dir, "")
	tampered.KeepAccess()
	if tampered.IsChainPeer(phone.Identity().DeviceID, pk) {
		t.Fatal("took a tampered chain")
	}

	host.ClearAccountChain()
	if host.IsTrusted(phone.Identity().DeviceID, pk) {
		t.Fatal("trusted after clearing")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("chain file left behind")
	}
}

func TestLegacyRecoveryOnlyFromStoredHistory(t *testing.T) {
	host, _ := LoadOrCreateStore(t.TempDir(), "")
	host.KeepAccess()
	me, _ := devicechain.DeviceSigner(host.Identity().PrivateKey)
	legacy := legacychain.Signer()
	k, rk := me.Keys(), legacy.Keys()
	st := devicechain.NewState("old")
	g, err := st.Next(me, devicechain.Record{Op: devicechain.OpGenesis, DeviceID: me.ID, DeviceKeys: &k, Recovery: &rk}, time.Now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	if err := host.SetAccountChain("old", []devicechain.Record{g}); err != nil {
		t.Fatal(err)
	}
	if err := st.Apply(g); err != nil {
		t.Fatal(err)
	}
	phone, _ := LoadOrCreateStore(t.TempDir(), "")
	other, _ := devicechain.DeviceSigner(phone.Identity().PrivateKey)
	pk := other.Keys()
	r, err := st.Next(legacy, devicechain.Record{Op: devicechain.OpAdd, DeviceID: other.ID, DeviceKeys: &pk}, time.Now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := host.ExtendAccountChain([]devicechain.Record{r}); ok || err != ErrChainFromService {
		t.Fatalf("peer recovery: %v %v", ok, err)
	}
	if err := host.SetAccountChain("old", []devicechain.Record{g, r}); err != nil {
		t.Fatal(err)
	}
}

func TestSetAccountChainSkipsUnchangedWrites(t *testing.T) {
	dir := t.TempDir()
	host, err := LoadOrCreateStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	host.KeepAccess()
	me, err := devicechain.DeviceSigner(host.Identity().PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	k := me.Keys()
	st := devicechain.NewState("acct1")
	g, err := st.Next(me, devicechain.Record{Op: devicechain.OpGenesis, DeviceID: me.ID, DeviceKeys: &k, Recovery: &k}, time.Now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	if err := host.SetAccountChain("acct1", []devicechain.Record{g}); err != nil {
		t.Fatal(err)
	}

	past := time.Now().Add(-time.Hour)
	chainPath := filepath.Join(dir, chainFile)
	accessPath := filepath.Join(dir, accessFile)
	for _, p := range []string{chainPath, accessPath} {
		if err := os.Chtimes(p, past, past); err != nil {
			t.Fatalf("chtimes %s: %v", p, err)
		}
	}

	if err := host.SetAccountChain("acct1", []devicechain.Record{g}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{chainPath, accessPath} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("stat %s: %v", p, err)
		}
		if !info.ModTime().Equal(past) {
			t.Fatalf("%s rewritten on unchanged chain (mtime %v != %v)", filepath.Base(p), info.ModTime(), past)
		}
	}
}
