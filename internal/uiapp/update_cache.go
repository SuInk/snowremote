package uiapp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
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
	lock, err := s.lockCache(ctx)
	if err != nil {
		<-s.downloading
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		log.Printf("updates: cache unavailable: %v", err)
		return s.UpdateSource.Open(ctx, url)
	}
	release := func() {
		lock.Close()
		<-s.downloading
	}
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
	// Only the production mirror supports resuming. Bind unfinished bytes to
	// the signed content, never just the URL (canary URLs can be reused).
	mirror, resumable := s.UpdateSource.(*mirrorSource)
	pattern := ".partial-"
	if resumable {
		pattern += fmt.Sprintf("%x-", sha256.Sum256([]byte(item.signature)))
	}
	prefix, offset := s.partialUpdate(item, pattern, resumable)
	if offset == item.size {
		release()
		return prefix, nil
	}
	var body io.ReadCloser
	if prefix != nil {
		var partial bool
		body, partial, err = mirror.openRange(ctx, url, offset, item.size)
		if err != nil || !partial {
			prefix.Close()
			if err == nil {
				os.Remove(prefix.Name())
			}
		} else {
			body = &resumedUpdate{Reader: io.MultiReader(io.LimitReader(prefix, offset), body), prefix: prefix, tail: body}
		}
	} else {
		body, err = s.UpdateSource.Open(ctx, url)
	}
	if err != nil {
		release()
		return nil, err
	}
	tmp, err := os.CreateTemp(s.dir, pattern+"*")
	if err != nil {
		log.Printf("updates: cannot cache package: %v", err)
		release()
		return body, nil
	}
	return &cachingBody{ReadCloser: body, tmp: tmp, path: path, item: item, pub: s.pub, release: release, resumable: resumable}, nil
}

// Recover the longest prefix even after a crash during a previous resume.
// A process can also exit between the final write and publishing the file.
func (s *cachedUpdateSource) partialUpdate(item updateFile, pattern string, resumable bool) (*os.File, int64) {
	var prefix *os.File
	var offset int64
	entries, _ := os.ReadDir(s.dir)
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".partial-") {
			continue
		}
		st, e := entry.Info()
		if e != nil || !st.Mode().IsRegular() {
			continue
		}
		name := filepath.Join(s.dir, entry.Name())
		if time.Since(st.ModTime()) > 24*time.Hour {
			os.Remove(name)
			continue
		}
		if !resumable || !strings.HasPrefix(entry.Name(), pattern) {
			continue
		}
		if st.Size() <= offset || st.Size() > item.size {
			os.Remove(name)
			continue
		}
		f, e := os.Open(name)
		if e != nil {
			continue
		}
		if st.Size() == item.size && !item.valid(f, s.pub) {
			f.Close()
			os.Remove(name)
			continue
		}
		if prefix != nil {
			prefix.Close()
			os.Remove(prefix.Name())
		}
		prefix, offset = f, st.Size()
	}
	return prefix, offset
}

// Keep the lock file in place. Closing the handle releases the OS lock
// even when an updater exits without finishing a download.
func (s *cachedUpdateSource) lockCache(ctx context.Context) (*os.File, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		ok, err := tryUpdateLock(f)
		if err != nil {
			f.Close()
			return nil, err
		}
		if ok {
			return f, nil
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

type resumedUpdate struct {
	io.Reader
	prefix *os.File
	tail   io.ReadCloser
}

func (r *resumedUpdate) Close() error {
	r.prefix.Close()
	return r.tail.Close()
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
	tmp       *os.File
	path      string
	item      updateFile
	pub       ed25519.PublicKey
	release   func()
	resumable bool
	written   int64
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
	b.written += int64(n)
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
		valid := b.item.valid(b.tmp, b.pub)
		closed := b.tmp.Close() == nil
		if old, ok := b.ReadCloser.(*resumedUpdate); ok && closed {
			if st, e := os.Stat(old.prefix.Name()); e == nil && b.written >= st.Size() {
				os.Remove(old.prefix.Name())
			}
		}
		if closed && valid {
			if e := os.Rename(b.tmp.Name(), b.path); e != nil {
				log.Printf("updates: cannot save package: %v", e)
				os.Remove(b.tmp.Name())
			}
		} else if !closed || !b.resumable || b.written == 0 || b.written >= b.item.size {
			os.Remove(b.tmp.Name())
		}
	}
	return err
}
