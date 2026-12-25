package uiapp

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

// shortDir is a folder whose path leaves room for a socket's.
func shortDir(t *testing.T) string {
	dir, err := os.MkdirTemp("/tmp", "arv")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestWindowsOfAnAppShareAViewer(t *testing.T) {
	socket := filepath.Join(shortDir(t), "viewers", "a.sock")
	var mu sync.Mutex
	var started, shown []uint32
	open := func(id uint32) {
		openInAppViewer(socket, viewerAsk{Endpoint: "x:1", Window: id}, func() error {
			mu.Lock()
			started = append(started, id)
			mu.Unlock()
			go func() {
				time.Sleep(200 * time.Millisecond) // an app takes a moment to be up
				if err := serveViewerAsks(socket, func(ask viewerAsk) bool {
					mu.Lock()
					defer mu.Unlock()
					shown = append(shown, ask.Window)
					return ask.Window != 9 // 9: it is quitting
				}); err != nil {
					t.Error(err)
				}
			}()
			return nil
		})
	}
	// Opened quickly, one after the other: one viewer, asked for the rest.
	var wg sync.WaitGroup
	for id := uint32(1); id <= 3; id++ {
		wg.Go(func() { open(id) })
	}
	wg.Wait()
	mu.Lock()
	all := append(slices.Clone(started), shown...)
	slices.Sort(all)
	if len(started) != 1 || !slices.Equal(all, []uint32{1, 2, 3}) {
		t.Fatalf("started %v, shown there %v", started, shown)
	}
	started = nil
	mu.Unlock()
	open(9)
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(started, []uint32{9}) {
		t.Fatalf("a viewer on its way out: started %v", started)
	}
}

// What a crashed viewer left behind is no viewer.
func TestAppViewerLeftSocket(t *testing.T) {
	socket := filepath.Join(shortDir(t), "a.sock")
	if err := os.WriteFile(socket, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if askViewer(socket, viewerAsk{}) {
		t.Fatal("nobody is there")
	}
	if err := serveViewerAsks(socket, func(viewerAsk) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if !askViewer(socket, viewerAsk{Window: 1}) {
		t.Fatal("no answer")
	}
}

func TestAppViewerKey(t *testing.T) {
	a := &App{snapshot: protocol.StateSnapshot{Host: protocol.HostInfo{HostID: "mac"}, Apps: []protocol.AppEntry{
		{ID: "codex", Windows: []protocol.WindowInfo{{WindowID: 1}, {WindowID: 2}}},
		{ID: "notes", Windows: []protocol.WindowInfo{{WindowID: 3}}},
	}}}
	key := func(id uint32) string { return a.appViewerKey(protocol.WindowInfo{WindowID: id}) }
	one := key(1)
	if one == "" || one != key(2) || one == key(3) {
		t.Fatalf("keys %q %q %q", one, key(2), key(3))
	}
	a.snapshot.Host.HostID = "other"
	if key(1) == one {
		t.Fatal("the same app on another computer is another icon")
	}
	if key(7) != "" {
		t.Fatal("a window of no known app shares nothing")
	}
}

func TestViewerWith(t *testing.T) {
	defer func() { besides.list, besides.first = nil, nil }()
	viewer := func(ep string, ids ...uint32) *App {
		v := &App{viewer: true, endpointInput: ep, activeWindow: &protocol.WindowInfo{WindowID: ids[0]}}
		for _, id := range ids {
			v.viewerTabs = append(v.viewerTabs, protocol.WindowInfo{WindowID: id})
		}
		return v
	}
	first, second := viewer("a:1", 1, 2), viewer("b:1", 1)
	starting := &App{viewer: true, endpointInput: "a:1", autoOpenWinID: 5}
	besides.first, besides.list = first, []*App{second, starting}
	for _, tc := range []struct {
		ep   string
		id   uint32
		want *App
		tab  int
	}{{"a:1", 1, first, 0}, {"a:1", 2, first, 1}, {"b:1", 1, second, 0}, {"", 5, starting, -1}, {"b:1", 2, nil, -1}} {
		if v, tab := viewerWith(tc.ep, tc.id); v != tc.want || tab != tc.tab {
			t.Errorf("%s %d: tab %d of %p, want %d of %p", tc.ep, tc.id, tab, v, tc.tab, tc.want)
		}
	}
}
