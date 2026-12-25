package sshconn

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSplitAddr(t *testing.T) {
	for _, c := range []struct {
		typed, host string
		port        int
	}{
		{" nas.example ", "nas.example", 0},
		{"nas.example:2222", "nas.example", 2222},
		{"192.168.1.10", "192.168.1.10", 0},
		{"192.168.1.10:2222", "192.168.1.10", 2222},
		{"2001:db8::1", "2001:db8::1", 0},
		{"2001:db8::1:2222", "2001:db8::1:2222", 0}, // an address by itself, not one with a port
		{"[2001:db8::1]", "2001:db8::1", 0},
		{"[2001:db8::1]:2222", "2001:db8::1", 2222},
		{"[fe80::1%en0]:2222", "fe80::1%en0", 2222},
		{"fe80::1%en0", "fe80::1%en0", 0},
		{"【2001：db8：：1】：2222", "2001:db8::1", 2222},
	} {
		host, port, err := splitAddr(c.typed)
		if err != nil || host != c.host || port != c.port {
			t.Errorf("%q: %q %d %v, want %q %d", c.typed, host, port, err, c.host, c.port)
		}
	}
	for _, typed := range []string{"2001:db8::zz", "[2001:db8::1", "[2001:db8::1]:", "[2001:db8::1]:70000", "[]", ":22", "nas:ssh", "ssh://nas"} {
		if host, port, err := splitAddr(typed); !errors.Is(err, ErrBadAddr) {
			t.Errorf("%q: %q %d %v, want ErrBadAddr", typed, host, port, err)
		}
	}
}

func TestIPv6Names(t *testing.T) {
	for _, c := range []struct {
		h                    Host
		target, dial, masked string
	}{
		{Host{Addr: "2001:db8::1", User: "me"}, "me@2001:db8::1", "[2001:db8::1]:22", "2001:•••"},
		{Host{Addr: "2001:db8::1", User: "me", Port: 2222}, "me@[2001:db8::1]:2222", "[2001:db8::1]:2222", "2001:•••"},
		{Host{Addr: "fe80::1%en0", Kind: KindVNC}, "fe80::1%en0", "[fe80::1%en0]:5900", "fe80:•••"},
		{Host{Addr: "::1", Kind: KindVNC, Port: 5901}, "[::1]:5901", "[::1]:5901", "IPv6 主机"},
	} {
		if got := c.h.Target(); got != c.target {
			t.Errorf("target %q, want %q", got, c.target)
		}
		if got := c.h.HostPort(); got != c.dial {
			t.Errorf("dials %q, want %q", got, c.dial)
		}
		if got := c.h.DisplayLabel(); got != c.masked {
			t.Errorf("shown as %q, want %q", got, c.masked)
		}
	}
}

// A server saved with brackets by an earlier version, which couldn't connect to it, works now.
func TestOpenTakesOldAddressesApart(t *testing.T) {
	dir := t.TempDir()
	kept := `{"hosts":[{"id":"a","addr":"[2001:db8::1]:2222","port":22,"user":"me","auth":"key"},{"id":"b","addr":"[2001:db8::2]","port":2200,"user":"me","auth":"key"}]}`
	if err := os.WriteFile(filepath.Join(dir, "hosts.json"), []byte(kept), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"a": "[2001:db8::1]:2222", "b": "[2001:db8::2]:2200"} {
		if h, _ := st.Host(id); h.HostPort() != want {
			t.Errorf("%s dials %q, want %q", id, h.HostPort(), want)
		}
	}
}
