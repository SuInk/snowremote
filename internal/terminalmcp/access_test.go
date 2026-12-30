package terminalmcp

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"anyremote/internal/sshconn"
)

func TestClientRegistration(t *testing.T) {
	for _, tc := range []struct {
		client            Client
		initial, conflict string
	}{
		{Codex, "# keep me\n[mcp_servers.other]\ncommand = 'other program'", "[mcp_servers.snowremote]\nurl = 'https://example.org'"},
		{ClaudeCode, `{"other":9007199254740993,"mcpServers":{"existing":{"command":"other program"}}}`, `{"mcpServers":{"snowremote":{"command":"custom"}}}`},
	} {
		t.Run(string(tc.client), func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("CODEX_HOME", dir)
			t.Setenv("CLAUDE_CONFIG_DIR", dir)
			path, err := tc.client.path()
			if err != nil {
				t.Fatal(err)
			}
			write := func(s string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(s), 0600); err != nil {
					t.Fatal(err)
				}
			}
			read := func() string {
				t.Helper()
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			configDir := filepath.Join(dir, "a b 'quoted' 目录")
			write(tc.initial)
			if ok, err := tc.client.Register(configDir, false); err != nil || ok || read() != tc.initial {
				t.Fatalf("preflight: %v %v", ok, err)
			}
			if ok, err := tc.client.Register(configDir, true); err != nil || !ok {
				t.Fatalf("register: %v %v", ok, err)
			}
			first := read()
			if !strings.Contains(first, "other program") || !strings.Contains(first, "-settings") || !strings.Contains(first, "-config-dir") {
				t.Fatal(first)
			}
			if tc.client == Codex && !strings.HasPrefix(first, tc.initial) || tc.client == ClaudeCode && !strings.Contains(first, "9007199254740993") {
				t.Fatal(first)
			}
			if ok, err := tc.client.Register(configDir, true); !ok || err != nil || first != read() {
				t.Fatalf("idempotency: %v %v", ok, err)
			}
			write(tc.conflict)
			if _, err := tc.client.Register(configDir, true); !errors.Is(err, ErrConflict) || read() != tc.conflict {
				t.Fatalf("conflict: %v %s", err, read())
			}
			write("[broken")
			if _, err := tc.client.Register(configDir, true); err == nil || read() != "[broken" {
				t.Fatal("overwrote invalid config")
			}
		})
	}
}

func TestLiveAccess(t *testing.T) {
	dir := t.TempDir()
	st, err := sshconn.Open(filepath.Join(dir, "ssh"))
	if err != nil {
		t.Fatal(err)
	}
	add := func(name string) sshconn.Host {
		h, err := st.Save(sshconn.Host{Name: name, Addr: name + ".example", User: "dev"})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	first, second := add("first"), add("second")
	b := newBridge(config{})
	b.reload = liveConfig(t.Context(), dir, nil)
	defer b.shutdown()
	go b.watchAccess(t.Context())
	if len(b.current().targets) != 0 {
		t.Fatal("targets exposed before enabling")
	}
	save := func(a Access) {
		t.Helper()
		if err := SaveAccess(dir, a); err != nil {
			t.Fatal(err)
		}
	}
	a := Access{Enabled: true, SSH: map[string]string{first.ID: first.Target(), second.ID: second.Target(), "deleted": "removed"}}
	save(a)
	cfg := b.current()
	if len(cfg.targets) != 2 {
		t.Fatalf("wrong selection %+v", cfg.targets)
	}
	manual, err := configure(dir, nil, []string{first.ID})
	if err != nil {
		t.Fatal(err)
	}
	limited := liveConfig(t.Context(), dir, &manual)
	if len(limited().targets) != 1 {
		t.Fatal("expanded a manual grant")
	}
	attach := func(h sshconn.Host) <-chan struct{} {
		term := newTerminal()
		term.target, _ = cfg.find("ssh:" + h.ID)
		done := make(chan struct{})
		term.disconnect = func() error { close(done); return nil }
		b.mu.Lock()
		b.handles[h.ID] = term
		b.mu.Unlock()
		return done
	}
	one, two := attach(first), attach(second)
	delete(a.SSH, first.ID)
	save(a)
	select {
	case <-one:
	case <-time.After(4 * time.Second):
		t.Fatal("idle handle stayed open")
	}
	if _, err := b.get(second.ID); err != nil {
		t.Fatal("revoked an unrelated target")
	}
	if len(limited().targets) != 0 {
		t.Fatal("manual flag overrode revocation")
	}
	a.Enabled = false
	save(a)
	if _, err := b.get(second.ID); err == nil {
		t.Fatal("master switch left handle active")
	}
	select {
	case <-two:
	case <-time.After(time.Second):
		t.Fatal("connection not closed")
	}
	a.Enabled = true
	save(a)
	if len(b.current().targets) != 1 {
		t.Fatal("did not recover the selection")
	}
	second.User = "root"
	if _, err := st.Save(second); err != nil {
		t.Fatal(err)
	}
	if len(b.current().targets) != 0 {
		t.Fatal("SSH destination changed under an existing authorization")
	}
	raw, err := os.ReadFile(accessFile(dir))
	if err != nil || bytes.Contains(raw, []byte("root")) {
		t.Fatalf("grant overwritten: %v %s", err, raw)
	}
	if err := os.WriteFile(accessFile(dir), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if len(b.current().targets) != 0 {
		t.Fatal("invalid file must disable all targets")
	}
}
