package sshconn

import (
	"anyremote/internal/sshconn/sshtest"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type testServer = sshtest.Server

func startServer(t *testing.T, password string, allowed ssh.PublicKey) *testServer {
	t.Helper()
	srv, err := sshtest.Start(password, allowed)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	return srv
}

func readUntil(t *testing.T, r io.Reader, want string) {
	t.Helper()
	var got []byte
	buf := make([]byte, 256)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		n, err := r.Read(buf)
		got = append(got, buf[:n]...)
		if strings.Contains(string(got), want) {
			return
		}
		if err != nil {
			break
		}
	}
	t.Fatalf("want %q, got %q", want, got)
}

func TestKeySignInAfterTrustingHost(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	line, err := st.PublicKey("anyremote@test phone")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(line, "ssh-ed25519 ") || !strings.HasSuffix(line, " anyremote@test-phone") {
		t.Fatalf("public key line %q", line)
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	srv := startServer(t, "", pub)
	h, err := st.Save(Host{Name: "box", Addr: srv.Addr, Port: srv.Port, User: "me"})
	if err != nil {
		t.Fatal(err)
	}

	// First time: the fingerprint is asked about.
	_, err = st.Dial(context.Background(), h, Options{})
	var unknown *UnknownHostError
	if !errors.As(err, &unknown) || !strings.HasPrefix(unknown.Fingerprint, "SHA256:") {
		t.Fatalf("first dial: want an unknown host, got %v", err)
	}
	sess, err := st.Dial(context.Background(), h, Options{Trust: unknown.Fingerprint, Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, sess, "welcome")
	if _, err := sess.Write([]byte("hi\n")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, sess, "HI")
	if err := sess.Resize(120, 40); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	resized := strings.Join(srv.Resized(), ",")
	if resized != "120x40" {
		t.Fatalf("window changes %q", resized)
	}
	_ = sess.Close()
	select {
	case <-sess.Done():
	case <-time.After(time.Second):
		t.Fatal("Done not closed")
	}

	// Trusted now, also from a store opened again.
	st2, err := Open(st.dir)
	if err != nil {
		t.Fatal(err)
	}
	sess, err = st2.Dial(context.Background(), h, Options{})
	if err != nil {
		t.Fatalf("second dial: %v", err)
	}
	_ = sess.Close()
}

func TestPasswordSignIn(t *testing.T) {
	st, _ := Open(t.TempDir())
	srv := startServer(t, "s3cret", nil)
	h, _ := st.Save(Host{Addr: srv.Addr, Port: srv.Port, User: "me", Auth: "password"})
	if _, err := st.Dial(context.Background(), h, Options{}); !errors.Is(err, ErrNeedPassword) {
		t.Fatalf("no password: %v", err)
	}
	var unknown *UnknownHostError
	_, err := st.Dial(context.Background(), h, Options{Password: "s3cret"})
	if !errors.As(err, &unknown) {
		t.Fatalf("want unknown host, got %v", err)
	}
	if _, err := st.Dial(context.Background(), h, Options{Password: "wrong", Trust: unknown.Fingerprint}); !errors.Is(err, ErrAuth) {
		t.Fatalf("wrong password: %v", err)
	}
	sess, err := st.Dial(context.Background(), h, Options{Password: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, sess, "welcome")
	_ = sess.Close()
}

func TestChangedHostKeyRefused(t *testing.T) {
	st, _ := Open(t.TempDir())
	srv := startServer(t, "pw", nil)
	h, _ := st.Save(Host{Addr: srv.Addr, Port: srv.Port, User: "me", Auth: "password"})
	var unknown *UnknownHostError
	_, err := st.Dial(context.Background(), h, Options{Password: "pw"})
	errors.As(err, &unknown)
	sess, err := st.Dial(context.Background(), h, Options{Password: "pw", Trust: unknown.Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	_ = sess.Close()

	// Another server on the same address and port.
	other := startServer(t, "pw", nil)
	h.Port = other.Port
	st.mu.Lock()
	st.known[h.hostPort()] = unknown.Fingerprint
	st.mu.Unlock()
	var changed *HostKeyChangedError
	if _, err := st.Dial(context.Background(), h, Options{Password: "pw"}); !errors.As(err, &changed) {
		t.Fatalf("want changed key, got %v", err)
	}
	// Even accepting the new one doesn't get past a changed key: it must be forgotten first.
	if _, err := st.Dial(context.Background(), h, Options{Password: "pw", Trust: changed.Now}); !errors.As(err, &changed) {
		t.Fatalf("trust over a changed key: %v", err)
	}
	if err := st.Forget(h); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Dial(context.Background(), h, Options{Password: "pw", Trust: changed.Now}); err != nil {
		t.Fatalf("after forgetting: %v", err)
	}
}

func TestHostsSavedAndRemoved(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	if _, err := st.Save(Host{Addr: "", User: "x"}); err == nil {
		t.Fatal("saved a host without an address")
	}
	b, _ := st.Save(Host{Name: "beta", Addr: "b.example", User: "u"})
	a, _ := st.Save(Host{Name: "Alpha", Addr: "a.example", User: "u", Port: 2222})
	if a.Auth != "key" || a.ID == "" || a.ID == b.ID {
		t.Fatalf("saved %+v", a)
	}
	if a.Target() != "u@a.example:2222" || b.Target() != "u@b.example" {
		t.Fatalf("targets %q %q", a.Target(), b.Target())
	}
	a.Name = "Alpha 2"
	if _, err := st.Save(a); err != nil {
		t.Fatal(err)
	}
	st2, _ := Open(dir)
	hs := st2.Hosts()
	if len(hs) != 2 || hs[0].Name != "Alpha 2" || hs[1].Name != "beta" {
		t.Fatalf("hosts %+v", hs)
	}
	_ = st2.Remove(b.ID)
	if hs := st2.Hosts(); len(hs) != 1 {
		t.Fatalf("after remove %+v", hs)
	}
}
