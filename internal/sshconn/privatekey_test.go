package sshconn

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testKeyVault map[string]string

func (v testKeyVault) ReadKey(slot string) string { return v[slot] }
func (v testKeyVault) WriteKey(slot, value string) bool {
	if value == "" {
		delete(v, slot)
	} else {
		v[slot] = value
	}
	return true
}

func TestPrivateKeyBoundToLogin(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	v := testKeyVault{}
	st.SetKeyVault(v)
	text, pub := newKeyPEM(t, "test secret")
	srv := startServer(t, "", pub)
	h := Host{Addr: srv.Addr, Port: srv.Port, User: "alex", Auth: "private"}
	for _, tc := range []struct {
		text, pass string
		want       error
	}{
		{"", "", ErrKeyRequired}, {"bogus", "", ErrKeyBad}, {text, "", ErrKeyPassphrase}, {text, "wrong", ErrKeyPassphraseWrong},
	} {
		if _, err := st.SaveWithPrivateKey(h, tc.text, tc.pass); !errors.Is(err, tc.want) {
			t.Fatalf("invalid input: %v", err)
		}
	}
	if len(v) != 0 || len(st.Hosts()) != 0 {
		t.Fatal("invalid key saved")
	}
	h, err := st.SaveWithPrivateKey(h, text, "test secret")
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 1 || len(st.Keys()) != 1 {
		t.Fatal("key escaped into global credentials")
	}
	for _, name := range []string{"hosts.json", "credentials.json"} {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		if strings.Contains(string(b), "PRIVATE KEY") || strings.Contains(string(b), "test secret") {
			t.Fatal("secret leaked to disk")
		}
	}
	st, _ = Open(dir)
	st.SetKeyVault(v)
	h, _ = st.Host(h.ID)
	h.Name = "Renamed"
	if _, err := st.Save(h); err != nil {
		t.Fatal(err)
	}
	var unknown *UnknownHostError
	if _, err := st.Dial(context.Background(), h, Options{}); !errors.As(err, &unknown) {
		t.Fatalf("host check: %v", err)
	}
	sess, err := st.Dial(context.Background(), h, Options{Trust: unknown.Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	_ = sess.Close()
	for _, change := range []func(*Host){
		func(x *Host) { x.User = "sam" }, func(x *Host) { x.Port++ }, func(x *Host) { x.Addr = "example.invalid" }, func(x *Host) { x.ID = "other" },
	} {
		x := h
		change(&x)
		if _, err := st.Save(x); !errors.Is(err, ErrKeyRequired) {
			t.Fatal("key carried over after login change")
		}
		if _, err := st.privateSigner(x); !errors.Is(err, ErrKeyRequired) {
			t.Fatal("wrong login could use key")
		}
	}
	local, err := st.Save(Host{Addr: h.Addr, Port: h.Port, User: h.User, Auth: "key"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Dial(context.Background(), local, Options{}); !errors.Is(err, ErrAuth) {
		t.Fatalf("global login used private key: %v", err)
	}
	other, _ := newKeyPEM(t, "")
	replaced, err := st.SaveWithPrivateKey(h, other, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 1 || v[h.keySlot()] != "" {
		t.Fatal("old slot not removed")
	}
	if _, err := st.AddKey("global", text, "test secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Dial(context.Background(), replaced, Options{}); !errors.Is(err, ErrAuth) {
		t.Fatalf("private login used global key: %v", err)
	}
	if err := st.Remove(h.ID); err != nil || len(v) != 0 {
		t.Fatalf("remove: %v", err)
	}
}

func TestPrivateKeyRollback(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	text, _ := newKeyPEM(t, "")
	v := testKeyVault{}
	st.SetKeyVault(v)
	h, err := st.SaveWithPrivateKey(Host{Addr: "example.invalid", User: "alex", Auth: "private"}, text, "")
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, "hosts.json.tmp")
	if err := os.Mkdir(tmp, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveWithPrivateKey(h, text, ""); err == nil {
		t.Fatal("write should fail")
	}
	if len(v) != 1 || v[h.keySlot()] == "" {
		t.Fatal("lost saved key")
	}
	if err := os.Remove(tmp); err != nil {
		t.Fatal(err)
	}
	h.Auth = "password"
	if _, err := st.Save(h); err != nil || len(v) != 0 {
		t.Fatalf("switch to password: %v", err)
	}
}
