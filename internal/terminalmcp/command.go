// Package terminalmcp exposes selected SnowRemote and SSH terminals to one local
// MCP client over stdio. Only local settings and launch flags can select destinations.
package terminalmcp

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"anyremote/internal/auth"
	"anyremote/internal/discovery"
	"anyremote/internal/sshconn"
)

type target struct {
	ID               string `json:"id"`
	Name             string `json:"name,omitempty"`
	hostID, endpoint string
	sshHost          sshconn.Host
}

type config struct {
	targets []target
	store   *auth.Store
	ssh     *sshconn.Store
	scanner *discovery.Scanner
}

// Run handles the mcp subcommand before either the desktop UI or host starts.
func Run(args []string) error {
	fs := flag.NewFlagSet("snowremote mcp", flag.ContinueOnError)
	dir := fs.String("config-dir", auth.DefaultConfigDir(), "SnowRemote configuration directory")
	settings := fs.Bool("settings", false, "Follow the desktop MCP switch and selected targets")
	list := fs.Bool("list", false, "List saved target IDs locally and exit")
	var hosts, servers []string
	fs.Func("host", "Allow an SnowRemote device ID, optionally ID=host:port (repeatable)", func(v string) error {
		hosts = append(hosts, v)
		return nil
	})
	fs.Func("ssh", "Allow a saved SSH server ID (repeatable)", func(v string) error {
		servers = append(servers, v)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *dir == "" || *settings && (*list || len(hosts)+len(servers) > 0) {
		return errors.New("usage: mcp -list | mcp -settings | mcp [-host ID[=host:port]] [-ssh ID]")
	}
	if *list {
		return inventory(*dir, os.Stdout)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var manual *config
	if !*settings {
		cfg, err := configure(*dir, hosts, servers)
		if err != nil {
			return err
		}
		manual = &cfg
	}
	b := newBridge(config{})
	b.logDir = *dir
	b.reload = liveConfig(ctx, *dir, manual)
	go b.watchAccess(ctx)
	defer b.shutdown()
	return b.server().Run(ctx, &mcp.StdioTransport{})
}

func inventory(dir string, w io.Writer) error {
	if _, err := os.Stat(filepath.Join(dir, "identity.json")); err == nil {
		store, err := auth.LoadOrCreateStore(dir, "")
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "This device: %s\n", store.Identity().DeviceID)
		pinned := store.PinnedHosts()
		for _, id := range slices.Sorted(maps.Keys(pinned)) {
			fmt.Fprintf(w, "-host %s", id)
			if name := pinned[id]; name != "" {
				fmt.Fprintf(w, "  %q", name)
			}
			fmt.Fprintln(w)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "ssh", "hosts.json")); os.IsNotExist(err) {
		return nil
	}
	st, err := sshconn.Open(filepath.Join(dir, "ssh"))
	if err != nil {
		return err
	}
	for _, h := range st.Hosts() {
		if h.Proto() == sshconn.KindSSH {
			fmt.Fprintf(w, "-ssh %s  %q\n", h.ID, h.DisplayLabel())
		}
	}
	return nil
}

func configure(dir string, hosts, servers []string) (config, error) {
	return selectTargets(dir, hosts, servers, true)
}

func selectTargets(dir string, hosts, servers []string, strict bool) (config, error) {
	var cfg config
	if strict && len(hosts)+len(servers) == 0 {
		return cfg, errors.New("select at least one -host or -ssh target (use mcp -list for IDs)")
	}
	if len(hosts) > 0 {
		if _, err := os.Stat(filepath.Join(dir, "identity.json")); err != nil {
			return cfg, err
		}
		st, err := auth.LoadOrCreateStore(dir, "")
		if err != nil {
			return cfg, err
		}
		cfg.store = st
		pinned := st.PinnedHosts()
		for _, spec := range hosts {
			id, ep, fixed := strings.Cut(spec, "=")
			name, ok := pinned[id]
			if !ok {
				if !strict {
					continue
				}
				return cfg, fmt.Errorf("unknown or local device %q, connect in SnowRemote first", id)
			}
			if fixed && strings.TrimSpace(ep) == "" {
				return cfg, errors.New("missing host address")
			}
			if !fixed && cfg.scanner == nil {
				cfg.scanner = discovery.NewScanner()
			}
			cfg.targets = append(cfg.targets, target{ID: "host:" + id, Name: name, hostID: id, endpoint: ep})
		}
	}
	if len(servers) > 0 {
		st, err := sshconn.Open(filepath.Join(dir, "ssh"))
		if err != nil {
			return cfg, err
		}
		cfg.ssh = st
		for _, id := range servers {
			h, ok := st.Host(id)
			if !ok || id == "" || h.Proto() != sshconn.KindSSH {
				if !strict {
					continue
				}
				return cfg, fmt.Errorf("unknown SSH server %q", id)
			}
			cfg.targets = append(cfg.targets, target{ID: "ssh:" + id, Name: h.DisplayLabel(), sshHost: h})
		}
	}
	slices.SortFunc(cfg.targets, func(a, b target) int { return strings.Compare(a.ID, b.ID) })
	for i := 1; i < len(cfg.targets); i++ {
		if cfg.targets[i-1].ID == cfg.targets[i].ID {
			return cfg, fmt.Errorf("duplicate target %q", cfg.targets[i].ID)
		}
	}
	return cfg, nil
}
