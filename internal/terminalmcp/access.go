package terminalmcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/protocol"
)

// Access is separate from ui_settings.json: a viewer saving old preferences
// must never undo a revocation. SSH grants bind the saved ID to its destination.
type Access struct {
	Enabled bool              `json:"enabled"`
	Devices []string          `json:"devices,omitempty"`
	SSH     map[string]string `json:"ssh,omitempty"`
}

func accessFile(dir string) string {
	if dir == "" {
		dir = auth.DefaultConfigDir()
	}
	return filepath.Join(dir, "mcp.json")
}

func LoadAccess(dir string) (Access, error) {
	var a Access
	data, err := os.ReadFile(accessFile(dir))
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	if err = json.Unmarshal(data, &a); err != nil {
		return Access{}, err
	}
	return a, nil
}

func SaveAccess(dir string, a Access) error {
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(accessFile(dir), append(data, '\n'))
}

func atomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".anyremote-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// liveConfig is called under the bridge lock. A manual command line can only
// narrow desktop permissions once the user has configured them.
func liveConfig(ctx context.Context, dir string, manual *config) func() config {
	var cached config
	var last string
	var scanning context.CancelFunc
	managed := manual == nil
	return func() config {
		data, err := os.ReadFile(accessFile(dir))
		if !managed && errors.Is(err, os.ErrNotExist) {
			if manual.scanner != nil && scanning == nil {
				var scanCtx context.Context
				scanCtx, scanning = context.WithCancel(ctx)
				manual.scanner.Start(scanCtx, protocol.DefaultPort)
			}
			return *manual
		}
		if !managed && scanning != nil {
			scanning()
			scanning = nil
		}
		managed = true
		var a Access
		if err != nil || json.Unmarshal(data, &a) != nil || !a.Enabled {
			a = Access{}
			data = nil
		}
		key := string(data)
		if len(a.SSH) > 0 {
			// Editing or removing a saved destination also invalidates its grant.
			raw, _ := os.ReadFile(filepath.Join(dir, "ssh", "hosts.json"))
			key += "\x00" + string(raw)
		}
		if key == last {
			return cached
		}
		last = key
		if scanning != nil {
			scanning()
			scanning = nil
		}
		cached = config{}
		if !a.Enabled {
			return cached
		}
		var hosts, servers []string
		for _, id := range a.Devices {
			if id == "" || strings.Contains(id, "=") {
				continue
			}
			spec := id
			if manual != nil {
				dst, ok := manual.find("host:" + id)
				if !ok {
					continue
				}
				if dst.endpoint != "" {
					spec += "=" + dst.endpoint
				}
			}
			hosts = append(hosts, spec)
		}
		for id := range a.SSH {
			if manual != nil {
				if _, ok := manual.find("ssh:" + id); !ok {
					continue
				}
			}
			servers = append(servers, id)
		}
		cfg, err := selectTargets(dir, hosts, servers, false)
		if err != nil {
			last = "" // retry transient read errors on the next call
			return cached
		}
		cfg.targets = slices.DeleteFunc(cfg.targets, func(t target) bool {
			return t.hostID == "" && a.SSH[t.sshHost.ID] != t.sshHost.Target()
		})
		if cfg.scanner != nil {
			var scanCtx context.Context
			scanCtx, scanning = context.WithCancel(ctx)
			cfg.scanner.Start(scanCtx, protocol.DefaultPort)
		}
		cached = cfg
		return cached
	}
}

// Check even when the AI is idle, so a revoked shell cannot stay attached.
func (b *bridge) watchAccess(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			b.current()
		}
	}
}

func (b *bridge) current() config {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reload == nil {
		return b.config
	}
	cfg := b.reload()
	for handle, t := range b.handles {
		dst, ok := cfg.find(t.target.ID)
		if !ok || dst.sshHost != t.target.sshHost {
			delete(b.handles, handle)
			t.finish("access revoked")
			go t.disconnect()
		}
	}
	return cfg
}
