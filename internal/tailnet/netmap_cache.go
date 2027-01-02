package tailnet

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tailscale.com/ipn/ipnext"
	"tailscale.com/ipn/ipnlocal"
	"tailscale.com/ipn/ipnlocal/netmapcache"
	"tailscale.com/types/logger"
	"tailscale.com/types/netmap"
)

// The node keeps the last network map (this device, its peers, the relays) in its state directory,
// so that the next start is on the tailnet without first waiting seconds for the control server.
//
// Tailscale reads such a cache at every start when there is one, but writes it only for tailnets
// whose policy sets cache-network-maps, and removes it as soon as a map without that is in use, the
// cached one included. So the node keeps a copy of its own (savedDir) and puts it where Tailscale
// looks (cacheDir) at each start. The control server's map still replaces it as soon as it arrives.
// Logout removes the profile data directory, both included.

const (
	savedDir = "anyremote-netmap"
	cacheDir = "netmap-cache"

	netmapSaveRetry = time.Second      // until the control server's own map is there to save
	netmapSaveEvery = 10 * time.Minute // then, for peers that come and go
)

// backends are the running nodes' backends by state directory: tsnet hands them only to extensions.
var backends sync.Map // string → *ipnlocal.LocalBackend

func init() {
	ipnext.RegisterExtension(cacheExtName, func(_ logger.Logf, sb ipnext.SafeBackend) (ipnext.Extension, error) {
		lb, ok := sb.(*ipnlocal.LocalBackend)
		if !ok {
			return nil, ipnext.SkipExtension
		}
		return &cacheExt{lb: lb}, nil
	})
}

const cacheExtName = "anyremote-netmap-cache"

type cacheExt struct{ lb *ipnlocal.LocalBackend }

func (e *cacheExt) Name() string { return cacheExtName }

// Init runs as the backend starts, before it reads the disco key and the saved map.
func (e *cacheExt) Init(h ipnext.Host) error {
	dir := e.lb.TailscaleVarRoot()
	if dir == "" {
		return nil
	}
	backends.Store(dir, e.lb)
	if profile, _ := h.Profiles().CurrentProfileState(); profile.ID() != "" {
		if err := restoreNetmap(filepath.Join(dir, ipnlocal.ProfileDataDir, string(profile.ID()))); err != nil {
			log.Printf("[tailnet] saved network map: %v", err)
		}
	}
	if conn, ok := e.lb.Sys().MagicSock.GetOK(); ok {
		if k, err := discoKey(dir); err != nil {
			log.Printf("[tailnet] disco key: %v", err)
		} else if !setDiscoKey(conn, k) {
			log.Printf("[tailnet] this version of Tailscale takes no disco key")
		}
	}
	return nil
}

func (e *cacheExt) Shutdown() error {
	backends.CompareAndDelete(e.lb.TailscaleVarRoot(), e.lb)
	return nil
}

// restoreNetmap puts the saved map of the profile in dir, if any, where Tailscale reads it.
func restoreNetmap(dir string) error {
	saved := filepath.Join(dir, savedDir)
	if _, err := os.Stat(saved); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	cache := filepath.Join(dir, cacheDir)
	if err := os.RemoveAll(cache); err != nil {
		return err
	}
	if err := os.CopyFS(cache, os.DirFS(saved)); err != nil {
		_ = os.RemoveAll(cache) // half a map is worse than none
		return err
	}
	return os.Chmod(cache, 0o700)
}

var errNoFreshNetmap = errors.New("tailnet: no network map from the control server yet")

// errNoHomeRelay: the map was saved, but this device's relay isn't in it yet. A start from such a map
// measures the relays first, which takes 3 seconds where UDP doesn't get through.
var errNoHomeRelay = errors.New("tailnet: no relay chosen yet")

// netmapSaver reuses a single netmapcache.Cache per directory so Tailscale's
// built-in per-key digest cache (lastWrote) skips rewriting unchanged peer and
// control files on every periodic save.
type netmapSaver struct {
	dir   string
	cache *netmapcache.Cache
}

func (s *netmapSaver) close() {
	if s.cache != nil {
		_ = s.cache.Close(context.Background())
		s.cache = nil
		s.dir = ""
	}
}

func (s *netmapSaver) store(ctx context.Context, dir string, nm *netmap.NetworkMap) error {
	if s.cache == nil || s.dir != dir {
		s.close()
		store, err := netmapcache.NewStore(ctx, dir)
		if err != nil {
			return err
		}
		cache := netmapcache.NewCache(store)
		// Warm lastWrote from existing files on disk so even the first save
		// after a restart skips rewriting unchanged entries.
		_, _ = cache.Load(ctx)
		s.dir, s.cache = dir, cache
	}
	if err := s.cache.Store(ctx, nm); err != nil {
		return err
	}
	if !nm.SelfNode.Valid() || nm.SelfNode.HomeDERP() == 0 {
		return errNoHomeRelay
	}
	return nil
}

// saveNetmap writes the running node's network map for its next start.
func saveNetmap(ctx context.Context, dir string) error {
	var s netmapSaver
	defer s.close()
	return s.save(ctx, dir, false)
}

func (s *netmapSaver) save(ctx context.Context, dir string, skipNoRelay bool) error {
	v, ok := backends.Load(dir)
	if !ok {
		return errNoFreshNetmap
	}
	lb := v.(*ipnlocal.LocalBackend)
	nm := lb.NetMapWithPeers()
	if nm == nil || nm.Cached {
		return errNoFreshNetmap
	}
	if skipNoRelay && (!nm.SelfNode.Valid() || nm.SelfNode.HomeDERP() == 0) {
		return errNoHomeRelay
	}
	saved, err := lb.ProfileMkdirAll(lb.CurrentProfile().ID(), savedDir)
	if err != nil {
		return err
	}
	return s.store(ctx, saved, nm)
}

func storeNetmap(ctx context.Context, dir string, nm *netmap.NetworkMap) error {
	var s netmapSaver
	defer s.close()
	return s.store(ctx, dir, nm)
}

// keepNetmap saves the network map once the control server sent it, and now and then after.
func keepNetmap(ctx context.Context, dir string) {
	var saver netmapSaver
	defer saver.close()
	savedNoRelay := false
	for {
		wait := netmapSaveEvery
		if err := saver.save(ctx, dir, savedNoRelay); err != nil {
			wait = netmapSaveRetry
			if errors.Is(err, errNoHomeRelay) {
				savedNoRelay = true
			} else if !errors.Is(err, errNoFreshNetmap) {
				wait = time.Minute
			}
		} else {
			savedNoRelay = false
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
