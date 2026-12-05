package uiapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"sort"
	"strings"
	"sync"
	"time"

	"anyremote/internal/clientconn"
)

// Computers this app doesn't reach itself, but one it reaches passes it on to (see host/forward.go):
// asked every few seconds of each computer found nearby and of the connected one.

type relayedHost struct {
	HostID   string
	Name     string
	Via      string // the computer in between
	Endpoint string // ws://<via>/f/<host>/ws
	HasGUI   bool
	seen     time.Time
}

func (a *App) watchRelays(ctx context.Context) {
	t := time.NewTicker(6 * time.Second)
	defer t.Stop()
	var mu sync.Mutex
	found := map[string]relayedHost{}
	for {
		id := a.authStore.Identity()
		sources := map[string]string{}
		for _, h := range a.scanner.List() {
			if h.Host.HostID != id.DeviceID && !strings.HasPrefix(h.Endpoint, "127.") && time.Since(h.LastSeen) < 15*time.Second {
				sources[h.Endpoint] = h.Host.Hostname
			}
		}
		var wg sync.WaitGroup
		for ep, name := range sources {
			wg.Add(1)
			go func(ep, name string) {
				defer wg.Done()
				cctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
				defer cancel()
				peers, err := clientconn.FetchPeers(cctx, ep, id)
				if err != nil {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				for _, p := range peers {
					if p.HostID == id.DeviceID {
						continue
					}
					if old, ok := found[p.HostID]; ok && time.Since(old.seen) < 20*time.Second && old.Via < name {
						continue // one steady route
					}
					found[p.HostID] = relayedHost{HostID: p.HostID, Name: p.Hostname, Via: name, HasGUI: p.HasGUI,
						Endpoint: clientconn.FormatForwardEndpoint(ep, p.HostID), seen: time.Now()}
				}
			}(ep, name)
		}
		wg.Wait()
		mu.Lock()
		var list []relayedHost
		for k, h := range found {
			if time.Since(h.seen) > 30*time.Second {
				delete(found, k)
				continue
			}
			list = append(list, h)
		}
		mu.Unlock()
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
		a.runUI(func() { a.relayed = list })
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// relayVia is the computer the current connection goes through, or "" for a direct one.
func (a *App) relayVia() string {
	if a.conn == nil || clientconn.ForwardVia(a.conn.Endpoint()) == "" {
		return ""
	}
	for _, r := range a.relayed {
		if r.Endpoint == a.conn.Endpoint() {
			return r.Via
		}
	}
	return tr("其他电脑")
}

// sendFilesToWindow sends dropped files to the computer, which saves them in its
// ~/Downloads/AnyRemote and pastes them into windowID.
func (a *App) sendFilesToWindow(c *ui.Context, files []string, windowID uint32) {
	conn := a.conn
	if conn == nil {
		return
	}
	c.Toast(fmt.Sprintf(tr("正在发送 %d 个文件到电脑…"), len(files)))
	go func() {
		sent, pasted := 0, false
		var lastErr error
		for _, p := range files {
			f, err := os.Open(p)
			if err != nil {
				lastErr = err
				continue
			}
			st, err := f.Stat()
			if err != nil || st.IsDir() {
				f.Close()
				continue
			}
			res, err := conn.SendFile(fmt.Sprintf("d-%d", time.Now().UnixNano()), filepath.Base(p), f, st.Size(), windowID, true)
			f.Close()
			if err != nil {
				lastErr = err
				continue
			}
			sent++
			pasted = pasted || res.Pasted
		}
		a.runUI(func() {
			switch {
			case lastErr != nil && sent == 0:
				a.pendingToast = tr("文件没发出去：") + lastErr.Error()
			case pasted:
				a.pendingToast = fmt.Sprintf(tr("已发到电脑并粘贴（%d 个）"), sent)
			default:
				a.pendingToast = fmt.Sprintf(tr("已存到电脑的 下载/AnyRemote（%d 个）"), sent)
			}
		})
	}()
}
