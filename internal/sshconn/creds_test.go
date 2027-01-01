package sshconn

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"testing"

	"golang.org/x/crypto/ssh"
)

func newKeyPEM(t *testing.T, passphrase string) (string, ssh.PublicKey) {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	var blk *pem.Block
	var err error
	if passphrase == "" {
		blk, err = ssh.MarshalPrivateKey(priv, "test")
	} else {
		blk, err = ssh.MarshalPrivateKeyWithPassphrase(priv, "test", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := ssh.NewSignerFromKey(priv)
	return string(pem.EncodeToMemory(blk)), signer.PublicKey()
}

func TestAddedKeySignsIn(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	text, pub := newKeyPEM(t, "open sesame")
	if _, err := st.AddKey("laptop", text, ""); !errors.Is(err, ErrKeyPassphrase) {
		t.Fatalf("no passphrase: %v", err)
	}
	if _, err := st.AddKey("laptop", text, "nope"); !errors.Is(err, ErrKeyPassphraseWrong) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	if _, err := st.AddKey("junk", "hello", ""); !errors.Is(err, ErrKeyBad) {
		t.Fatalf("junk: %v", err)
	}
	k, err := st.AddKey("laptop", text, "open sesame")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddKey("again", text, "open sesame"); err == nil {
		t.Fatal("the same key added twice")
	}
	if k.Fingerprint != ssh.FingerprintSHA256(pub) {
		t.Fatal("fingerprint")
	}

	// A new store on the same folder still has it, and signs in to a server that only takes it.
	st, _ = Open(dir)
	keys := st.Keys()
	if len(keys) != 2 || keys[0].ID != DeviceKeyID || keys[1].Name != "laptop" {
		t.Fatalf("keys: %+v", keys)
	}
	srv := startServer(t, "", pub)
	h, _ := st.Save(Host{Addr: srv.Addr, Port: srv.Port, User: "me"})
	var unknown *UnknownHostError
	if _, err := st.Dial(context.Background(), h, Options{}); !errors.As(err, &unknown) {
		t.Fatalf("want unknown host, got %v", err)
	}
	sess, err := st.Dial(context.Background(), h, Options{Trust: unknown.Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	_ = sess.Close()
	if len(st.KnownServers()) != 1 {
		t.Fatal("server not trusted")
	}

	if err := st.RemoveKey(k.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Dial(context.Background(), h, Options{}); !errors.Is(err, ErrAuth) {
		t.Fatalf("key removed: %v", err)
	}
}

func TestRememberedPassword(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	srv := startServer(t, "s3cret", nil)
	h, _ := st.Save(Host{Addr: srv.Addr, Port: srv.Port, User: "me", Auth: "password"})
	var unknown *UnknownHostError
	_, err := st.Dial(context.Background(), h, Options{Password: "s3cret"})
	if !errors.As(err, &unknown) {
		t.Fatalf("want unknown host, got %v", err)
	}
	// Not remembered unless asked, nor when wrong.
	sess, err := st.Dial(context.Background(), h, Options{Password: "s3cret", Trust: unknown.Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	_ = sess.Close()
	if _, ok := st.Password(h.ID); ok {
		t.Fatal("remembered without asking")
	}
	if _, err := st.Dial(context.Background(), h, Options{Password: "bad", Remember: true}); !errors.Is(err, ErrAuth) {
		t.Fatalf("bad: %v", err)
	}
	if _, ok := st.Password(h.ID); ok {
		t.Fatal("a wrong password remembered")
	}
	sess, err = st.Dial(context.Background(), h, Options{Password: "s3cret", Remember: true})
	if err != nil {
		t.Fatal(err)
	}
	_ = sess.Close()

	st, _ = Open(dir)
	sess, err = st.Dial(context.Background(), h, Options{})
	if err != nil {
		t.Fatalf("remembered password: %v", err)
	}
	_ = sess.Close()

	// A password changed on the server: it is forgotten and asked for again.
	_ = st.SetPassword(h.ID, "old")
	if _, err := st.Dial(context.Background(), h, Options{}); !errors.Is(err, ErrNeedPassword) {
		t.Fatalf("stale password: %v", err)
	}
	if _, ok := st.Password(h.ID); ok {
		t.Fatal("stale password kept")
	}
	_ = st.Remove(h.ID)
}

func TestPasswordBoundToLogin(t *testing.T) {
	for name, change := range map[string]func(*Host){
		"user":     func(h *Host) { h.User = "other" },
		"server":   func(h *Host) { h.Addr = "other.example" },
		"port":     func(h *Host) { h.Port = 2222 },
		"protocol": func(h *Host) { h.Kind = KindRDP },
		"key":      func(h *Host) { h.Auth = "key" },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			st, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			h, err := st.Save(Host{Addr: "host.example", User: "demo", Auth: "password"})
			if err != nil {
				t.Fatal(err)
			}
			if err := st.SetPassword(h.ID, "test"); err != nil {
				t.Fatal(err)
			}
			h.Name = "Renamed"
			if _, err := st.Save(h); err != nil {
				t.Fatal(err)
			}
			if _, ok := st.Password(h.ID); !ok {
				t.Fatal("rename forgot password")
			}
			old := h
			change(&h)
			if _, err := st.Save(h); err != nil {
				t.Fatal(err)
			}
			if err := st.setDialPassword(old, "late"); err != nil {
				t.Fatal(err)
			}
			st, err = Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := st.Password(h.ID); ok {
				t.Fatal("reused password with different login")
			}
		})
	}
}
