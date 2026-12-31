package uiapp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"anyremote/internal/updatefeed"
)

// MyGo keeps its signing public key private to the updater. Check this copy
// against mygo.json in tests. MyGo still verifies every install independently.
const updateCachePublicKey = "RFghrtI+NVRNrOXbcRCOow8mzWS4jFroeu74wdBCjbc="

type updateFile struct {
	channel   string
	kind      string
	size      int64
	signature string
}

// Both the update window and background installer use this source. Keep at
// most one full and one incremental package for each channel, so a failed
// delta followed by the full download doesn't evict the delta on every retry.
type cachedUpdateSource struct {
	mygo.UpdateSource
	dir         string
	pub         ed25519.PublicKey
	mu          sync.Mutex
	files       map[bool]map[string]updateFile
	downloading chan struct{}
}

func cacheUpdates(src mygo.UpdateSource) *cachedUpdateSource {
	pub, err := updatefeed.ParsePublicKey(updateCachePublicKey)
	if err != nil {
		log.Printf("updates: package cache disabled: %v", err)
	}
	return &cachedUpdateSource{
		UpdateSource: src, dir: updatePath("update-cache"), pub: pub,
		files: make(map[bool]map[string]updateFile), downloading: make(chan struct{}, 1),
	}
}

// Always fetch the small manifest. A publisher may replace an artifact at
// the same URL or issue a new URL for byte-identical content.
func (s *cachedUpdateSource) Manifest(ctx context.Context, pre bool) (io.ReadCloser, error) {
	body, err := s.UpdateSource.Manifest(ctx, pre)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, updatefeed.MaxManifestSize+1))
	if err != nil {
		return nil, err
	}
	var m updatefeed.Manifest
	if len(data) <= updatefeed.MaxManifestSize && json.Unmarshal(data, &m) == nil {
		channel := channelStable
		if pre {
			channel = channelCanary
		}
		files := map[string]updateFile{m.URL: {channel, ".archive", m.Size, m.Signature}}
		for _, d := range m.Deltas {
			files[d.URL] = updateFile{channel, ".delta", d.Size, d.Signature}
		}
		s.mu.Lock()
		// Stable and canary can point to the same URL. Prefer the latest check.
		for url := range files {
			delete(s.files[!pre], url)
		}
		s.files[pre] = files
		s.mu.Unlock()
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (s *cachedUpdateSource) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	s.mu.Lock()
	item, ok := s.files[false][url]
	if !ok {
		item, ok = s.files[true][url]
	}
	s.mu.Unlock()
	if !ok || item.size <= 0 || item.size > updatefeed.MaxArchiveSize || item.signature == "" || s.pub == nil {
		return s.UpdateSource.Open(ctx, url)
	}
	// A simultaneous manual check can race an automatic download. Wait for
	// its verified file, but let cancellation interrupt the wait.
	select {
	case s.downloading <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	release := func() { <-s.downloading }
	path := filepath.Join(s.dir, item.channel+item.kind)
	for _, channel := range []string{channelStable, channelCanary} {
		f, err := os.Open(filepath.Join(s.dir, channel+item.kind))
		if err != nil {
			continue
		}
		if item.valid(f, s.pub) {
			release()
			return f, nil
		}
		f.Close()
	}
	body, err := s.UpdateSource.Open(ctx, url)
	if err != nil {
		release()
		return nil, err
	}
	// Stream to MyGo normally, preserving progress callbacks and its own
	// signature checks even if there's no room for a second copy.
	if err = os.MkdirAll(s.dir, 0o700); err == nil {
		// Abrupt process termination can leave a partial file without Close.
		entries, _ := os.ReadDir(s.dir)
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), ".partial-") {
				continue
			}
			if st, e := entry.Info(); e == nil && st.Mode().IsRegular() && time.Since(st.ModTime()) > 24*time.Hour {
				os.Remove(filepath.Join(s.dir, entry.Name()))
			}
		}
		var tmp *os.File
		tmp, err = os.CreateTemp(s.dir, ".partial-*")
		if err == nil {
			return &cachingBody{ReadCloser: body, tmp: tmp, path: path, item: item, pub: s.pub, release: release}, nil
		}
	}
	log.Printf("updates: cannot cache package: %v", err)
	release()
	return body, nil
}

func (item updateFile) valid(f *os.File, pub ed25519.PublicKey) bool {
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() != item.size {
		return false
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, item.size)); err != nil {
		return false
	}
	return updatefeed.Verify(pub, h.Sum(nil), item.signature) == nil
}

type cachingBody struct {
	io.ReadCloser
	tmp      *os.File
	path     string
	item     updateFile
	pub      ed25519.PublicKey
	release  func()
	complete bool
}

func (b *cachingBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if b.tmp != nil {
		if _, writeErr := b.tmp.Write(p[:n]); writeErr != nil {
			b.tmp.Close()
			os.Remove(b.tmp.Name())
			b.tmp = nil
		}
	}
	b.complete = err == io.EOF
	return n, err
}

func (b *cachingBody) Close() error {
	if b.release == nil {
		return nil
	}
	defer b.release()
	b.release = nil
	err := b.ReadCloser.Close()
	if b.tmp != nil {
		defer os.Remove(b.tmp.Name())
		valid := b.complete && b.item.valid(b.tmp, b.pub)
		if b.tmp.Close() == nil && valid {
			if e := os.Rename(b.tmp.Name(), b.path); e != nil {
				log.Printf("updates: cannot save package: %v", e)
			}
		}
	}
	return err
}
