package uiapp

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"anyremote/internal/updatefeed"
)

func TestCacheKeyMatchesUpdater(t *testing.T) {
	b, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct{ Updates struct{ PublicKey string } }
	if err := json.Unmarshal(b, &config); err != nil {
		t.Fatal(err)
	}
	if config.Updates.PublicKey != updateCachePublicKey {
		t.Fatal("package cache key must match the updater in mygo.json")
	}
	if _, err := updatefeed.ParsePublicKey(updateCachePublicKey); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateCache(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sign := func(data string) string {
		h := sha256.Sum256([]byte(data))
		return updatefeed.Sign(key, h[:])
	}
	const archive = "full archive"
	const delta = "patch"
	m := updatefeed.Manifest{Version: "9.0.0", URL: "app", Size: int64(len(archive)), Signature: sign(archive),
		Deltas: []updatefeed.Delta{{From: "8.0.0", URL: "diff", Size: int64(len(delta)), Signature: sign(delta)}}}
	var manifest, payload atomic.Value
	manifest.Store(m)
	payload.Store(archive)
	var downloads, patches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app", "/alternate":
			downloads.Add(1)
			io.WriteString(w, payload.Load().(string))
		case "/diff":
			patches.Add(1)
			io.WriteString(w, delta)
		default:
			json.NewEncoder(w).Encode(manifest.Load())
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	ctx := t.Context()
	read := func(body io.ReadCloser, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(body)
		if e := body.Close(); e != nil {
			t.Fatal(e)
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	start := func() *cachedUpdateSource {
		src := cacheUpdates(feedDir(srv.URL))
		src.dir, src.pub = dir, pub
		read(src.Manifest(ctx, false))
		return src
	}
	src := start()
	// An aborted or invalid response must not be reused.
	first, err := src.Open(ctx, "app")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.ReadFull(first, make([]byte, 2)); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := src.Open(cancelled, "app"); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting for another download: %v", err)
	}
	first.Close()
	for _, bad := range []string{"short", "FAKE archive", archive + "!"} {
		payload.Store(bad)
		read(src.Open(ctx, "app"))
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != ".lock" {
		t.Fatalf("kept incomplete or invalid packages: %v %v", entries, err)
	}
	payload.Store(archive)
	downloads.Store(0)
	first, err = src.Open(ctx, "app")
	if err != nil {
		t.Fatal(err)
	}
	waiter := make(chan error, 1)
	go func() {
		r, err := src.Open(ctx, "app")
		if err == nil {
			_, err = io.Copy(io.Discard, r)
			r.Close()
		}
		waiter <- err
	}()
	read(first, nil)
	if err := <-waiter; err != nil {
		t.Fatal(err)
	}
	read(src.Manifest(ctx, true))
	if read(src.Open(ctx, "app")) != archive || downloads.Load() != 1 {
		t.Fatal("a channel change downloaded the same archive twice")
	}
	for range 3 {
		src = start()
		if read(src.Open(ctx, "diff")) != delta || read(src.Open(ctx, "app")) != archive {
			t.Fatal("wrong package")
		}
	}
	if downloads.Load() != 1 || patches.Load() != 1 {
		t.Fatalf("full %d, delta %d", downloads.Load(), patches.Load())
	}
	m.URL = "alternate"
	manifest.Store(m)
	if read(start().Open(ctx, m.URL)) != archive || downloads.Load() != 1 {
		t.Fatal("new URL caused a redundant download")
	}
	if err := os.WriteFile(filepath.Join(dir, "stable.archive"), []byte(strings.Repeat("x", len(archive))), 0600); err != nil {
		t.Fatal(err)
	}
	if read(start().Open(ctx, m.URL)) != archive || downloads.Load() != 2 {
		t.Fatal("did not replace corrupt cache")
	}
	const changed = "next archive"
	m.Signature = sign(changed)
	manifest.Store(m)
	payload.Store(changed)
	for range 2 {
		if read(start().Open(ctx, m.URL)) != changed || downloads.Load() != 3 {
			t.Fatal("same URL and size but new signature must download exactly once")
		}
	}
}
