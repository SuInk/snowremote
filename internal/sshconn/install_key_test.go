package sshconn

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseInstallKeyOutput(t *testing.T) {
	r, err := parseInstallKeyOutput("INSTALLED:/etc/dropbear/authorized_keys\n")
	if err != nil || !r.OK || r.AlreadyExists || r.Path != "/etc/dropbear/authorized_keys" {
		t.Fatalf("installed: got %+v, err=%v", r, err)
	}
	r, err = parseInstallKeyOutput("EXISTS:/root/.ssh/authorized_keys\n")
	if err != nil || !r.OK || !r.AlreadyExists || r.Path != "/root/.ssh/authorized_keys" {
		t.Fatalf("exists: got %+v, err=%v", r, err)
	}
	if _, err := parseInstallKeyOutput("unexpected"); err == nil {
		t.Fatal("expected error for unrecognized output")
	}
}

func TestNormalizeAuthorizedKey(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pub, err := st.PublicKey("snowremote@test")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := normalizeAuthorizedKey("  " + pub + "\n"); err != nil || got != strings.TrimSpace(pub) {
		t.Fatalf("valid key failed: %q, %v", got, err)
	}
	for _, bad := range []string{"", "not-a-key", pub + "\necho pwned"} {
		if _, err := normalizeAuthorizedKey(bad); err == nil {
			t.Fatalf("expected error for invalid key %q", bad)
		}
	}
}

func TestSessionInstallPublicKey(t *testing.T) {
	st, _ := Open(t.TempDir())
	pub, err := st.PublicKey("snowremote@iPhone")
	if err != nil {
		t.Fatal(err)
	}
	srv := startServer(t, "pw", nil)
	srv.Exec = "INSTALLED:/etc/dropbear/authorized_keys\n"
	h, _ := st.Save(Host{Addr: srv.Addr, Port: srv.Port, User: "root", Auth: "password"})
	_, err = st.Dial(context.Background(), h, Options{Password: "pw"})
	var unknown *UnknownHostError
	if !errors.As(err, &unknown) {
		t.Fatal(err)
	}
	sess, err := st.Dial(context.Background(), h, Options{Password: "pw", Trust: unknown.Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	res, err := sess.InstallPublicKey(pub)
	if err != nil || !res.OK || res.AlreadyExists || res.Path != "/etc/dropbear/authorized_keys" {
		t.Fatalf("first install: %+v, err=%v", res, err)
	}

	srv.Exec = "EXISTS:/etc/dropbear/authorized_keys\n"
	res, err = sess.InstallPublicKey(pub)
	if err != nil || !res.OK || !res.AlreadyExists {
		t.Fatalf("duplicate install: %+v, err=%v", res, err)
	}
}

func TestInstallPublicKeyScriptLocalSh(t *testing.T) {
	shBin, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	st, _ := Open(t.TempDir())
	pub, err := st.PublicKey("snowremote@iPhone")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	// Pre-create an authorized_keys without trailing newline to verify clean newline handling.
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	authPath := filepath.Join(sshDir, "authorized_keys")
	if err := os.WriteFile(authPath, []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMockExistingKey000000000000000000000000000000 other@host"), 0o600); err != nil {
		t.Fatal(err)
	}

	run := func(key string) InstallKeyResult {
		t.Helper()
		cmd := exec.Command(shBin, "-c", installPublicKeyScript)
		cmd.Env = append(os.Environ(), "HOME="+home)
		cmd.Stdin = strings.NewReader(key + "\n")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("script failed: %v\n%s", err, out)
		}
		res, err := parseInstallKeyOutput(string(out))
		if err != nil {
			t.Fatalf("parse output %q: %v", out, err)
		}
		return res
	}

	r1 := run(pub)
	if !r1.OK || r1.AlreadyExists || r1.Path != authPath {
		t.Fatalf("first run: %+v (want path %s)", r1, authPath)
	}
	// Running again with a different comment must deduplicate by key type + body.
	parts := strings.Fields(pub)
	r2 := run(parts[0] + " " + parts[1] + " renamed@device")
	if !r2.OK || !r2.AlreadyExists {
		t.Fatalf("second run should deduplicate: %+v", r2)
	}
	content, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(content)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines in authorized_keys, got %d:\n%s", len(lines), content)
	}
}
