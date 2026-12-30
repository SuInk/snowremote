package terminalmcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/BurntSushi/toml"
)

type Client string

const (
	Codex      Client = "Codex"
	ClaudeCode Client = "Claude Code"
)

var ErrConflict = errors.New("an unrelated snowremote MCP server is already configured")

type registration struct {
	Command string   `toml:"command" json:"command"`
	Args    []string `toml:"args" json:"args"`
}

func (c Client) path() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch c {
	case Codex:
		dir := os.Getenv("CODEX_HOME")
		if dir == "" {
			dir = filepath.Join(home, ".codex")
		}
		return filepath.Join(dir, "config.toml"), nil
	case ClaudeCode:
		dir := os.Getenv("CLAUDE_CONFIG_DIR")
		if dir == "" {
			dir = home
		}
		return filepath.Join(dir, ".claude.json"), nil
	default:
		return "", errors.New("unknown MCP client")
	}
}

func launch(dir string) (registration, error) {
	exe, err := os.Executable()
	if err != nil {
		return registration{}, err
	}
	want := registration{exe, []string{"mcp", "-settings"}}
	if dir != "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return registration{}, err
		}
		want.Args = append(want.Args, "-config-dir", abs)
	}
	return want, nil
}

// LaunchJSON is the same stdio entry the two setup buttons install. No
// destinations or credentials belong in the prompt copied to a client.
func LaunchJSON(dir string) (string, error) {
	entry, err := launch(dir)
	if err != nil {
		return "", err
	}
	raw, err := json.MarshalIndent(map[string]map[string]registration{"mcpServers": {"snowremote": entry}}, "", "  ")
	return string(raw), err
}

// Register checks or adds one user-scoped stdio entry. The selection stays
// in SnowRemote, so a change never needs a second edit to a client's config.
func (c Client) Register(dir string, install bool) (bool, error) {
	path, err := c.path()
	if err != nil {
		return false, err
	}
	want, err := launch(dir)
	if err != nil {
		return false, err
	}
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return false, errors.New("configuration is not a regular file")
	}
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	var updated []byte
	var old registration
	var exists bool
	switch c {
	case Codex:
		var cfg struct {
			Servers map[string]registration `toml:"mcp_servers"`
		}
		if err = toml.Unmarshal(raw, &cfg); err != nil {
			return false, err
		}
		old, exists = cfg.Servers["snowremote"]
		if !exists && install {
			// Append only our table. Preserve all comments and unrelated sections.
			entry, err := toml.Marshal(want)
			if err != nil {
				return false, err
			}
			updated = append(slices.Clone(raw), []byte("\n[mcp_servers.snowremote]\n")...)
			updated = append(updated, entry...)
			if err = toml.Unmarshal(updated, &cfg); err != nil {
				return false, err
			}
		}
	case ClaudeCode:
		// Preserve unrelated values (including large numbers) as raw JSON.
		root := map[string]json.RawMessage{}
		if raw != nil {
			if err = json.Unmarshal(raw, &root); err != nil {
				return false, err
			}
			if root == nil {
				return false, errors.New("expected a JSON object")
			}
		}
		servers := map[string]json.RawMessage{}
		if data, ok := root["mcpServers"]; ok {
			if err = json.Unmarshal(data, &servers); err != nil {
				return false, err
			}
			if servers == nil {
				return false, errors.New("expected an mcpServers object")
			}
		}
		if data, ok := servers["snowremote"]; ok {
			exists = true
			if err = json.Unmarshal(data, &old); err != nil {
				return false, err
			}
		} else if install {
			servers["snowremote"], _ = json.Marshal(want)
			root["mcpServers"], _ = json.Marshal(servers)
			updated, err = json.MarshalIndent(root, "", "  ")
			if err != nil {
				return false, err
			}
			updated = append(updated, '\n')
		}
	}
	if exists {
		if old.Command != want.Command || !slices.Equal(old.Args, want.Args) {
			return false, ErrConflict
		}
		return true, nil
	}
	if !install {
		return false, nil
	}
	latest, readErr := os.ReadFile(path)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return false, readErr
	}
	if !bytes.Equal(raw, latest) || (raw == nil) != (latest == nil) {
		return false, errors.New("client configuration changed during setup")
	}
	if err = atomicWrite(path, updated); err != nil {
		return false, err
	}
	return true, nil
}
