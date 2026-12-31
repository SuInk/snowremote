package main

import (
	"runtime"

	"anyremote/internal/auth"
	"anyremote/internal/devicegroup"
	"anyremote/internal/host"
)

// Restore cached approvals before the first LAN connection can arrive.
func prepareGroup(dir string, srv *host.Server) (*devicegroup.Client, error) {
	store, err := auth.LoadOrCreateStore(dir, "")
	if err != nil {
		return nil, err
	}
	c := devicegroup.New(store, runtime.GOOS)
	c.Changed = srv.SetGroup
	c.Accept = srv.AcceptGroup
	srv.SetGroup(c.State(), nil)
	return c, nil
}
