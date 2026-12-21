package tailnet

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"unsafe"

	"go4.org/mem"
	"tailscale.com/types/key"
	"tailscale.com/wgengine/magicsock"
)

// Peers answer a node's path-finding (disco) messages only under a key they know, and Tailscale
// makes a new one at every start, which they learn from the control server. A node started from
// its saved network map (netmap_cache.go) is quicker than that: the first handshake was lost and
// WireGuard tries again only after 5 seconds. So the key stays the same between starts.

// discoKey is the node's disco key, kept in dir next to its other keys.
func discoKey(dir string) (key.DiscoPrivate, error) {
	path := filepath.Join(dir, "disco.key")
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return key.DiscoPrivate{}, err
	}
	if len(raw) != 32 {
		raw = make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return key.DiscoPrivate{}, err
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			return key.DiscoPrivate{}, err
		}
	}
	return key.DiscoPrivateFromRaw32(mem.B(raw)), nil
}

// setDiscoKey gives conn the key k, before the node starts. tsnet has no option for it
// (magicsock.Options.ForceDiscoKey is out of reach), so this reaches into the Conn; it reports
// false, leaving the key Tailscale made, when a new version of Tailscale looks different.
func setDiscoKey(conn *magicsock.Conn, k key.DiscoPrivate) bool {
	f := reflect.ValueOf(conn).Elem().FieldByName("discoAtomic")
	if !f.IsValid() {
		return false
	}
	set, ok := reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Interface().(interface{ Set(key.DiscoPrivate) })
	if !ok {
		return false
	}
	set.Set(k)
	return conn.DiscoPublicKey() == k.Public()
}
