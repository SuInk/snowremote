package uiapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"sync"
	"time"
)

const updateRelease = "https://github.com/SuInk/snowremote/releases/"

type releaseSource struct {
	release string
	client  *http.Client
	stall   time.Duration // a body that sends nothing for this long is given up
}

func newReleaseSource() *releaseSource {
	return &releaseSource{
		release: updateRelease, stall: time.Minute,
		client: &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       time.Minute,
		}},
	}
}

// Only signed manifests enter the updater. Numbered CI prereleases are
// manual downloads. Without a signed canary, offer the stable build.
func (s *releaseSource) Manifest(ctx context.Context, pre bool) (io.ReadCloser, error) {
	name := "update-" + runtime.GOOS + "-" + runtime.GOARCH + ".json"
	if pre {
		if body, err := s.get(ctx, s.release+"download/canary/"+name); err == nil {
			return body, nil
		}
	}
	return s.get(ctx, s.release+"latest/download/"+name)
}

func (s *releaseSource) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	return s.get(ctx, rawURL)
}

func (s *releaseSource) openRange(ctx context.Context, rawURL string, offset, size int64) (io.ReadCloser, bool, error) {
	body, partial, err := s.request(ctx, rawURL, offset, size)
	if offset > 0 && errors.Is(err, errBadUpdateRange) {
		return s.request(ctx, rawURL, 0, 0)
	}
	return body, partial, err
}

func (s *releaseSource) get(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	body, _, err := s.request(ctx, rawURL, 0, 0)
	return body, err
}

var errBadUpdateRange = errors.New("invalid update range")

func (s *releaseSource) request(ctx context.Context, rawURL string, offset, size int64) (io.ReadCloser, bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		cancel()
		return nil, false, err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		req.Header.Set("Accept-Encoding", "identity")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		cancel()
		return nil, false, err
	}
	if offset > 0 && resp.StatusCode == http.StatusPartialContent {
		want := fmt.Sprintf("bytes %d-%d/%d", offset, size-1, size)
		if resp.Header.Get("Content-Range") == want && (resp.ContentLength < 0 || resp.ContentLength == size-offset) {
			return newIdleBody(resp.Body, s.stall, cancel), true, nil
		}
		resp.Body.Close()
		cancel()
		return nil, false, errBadUpdateRange
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
			return nil, false, errBadUpdateRange
		}
		return nil, false, fmt.Errorf("GET %s: %s", rawURL, resp.Status)
	}
	return newIdleBody(resp.Body, s.stall, cancel), false, nil
}

// idleBody cancels its request when a read waits longer than stall: a
// connection the network dropped without a reset would hold the download
// until the socket times out, which may be never.
type idleBody struct {
	io.ReadCloser
	cancel context.CancelFunc
	timer  *time.Timer
	stall  time.Duration
	once   sync.Once
}

func newIdleBody(body io.ReadCloser, stall time.Duration, cancel context.CancelFunc) *idleBody {
	b := &idleBody{ReadCloser: body, cancel: cancel, stall: stall}
	b.timer = time.AfterFunc(stall, cancel)
	return b
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.timer.Reset(b.stall)
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.once.Do(func() { b.timer.Stop(); b.cancel() })
	return b.ReadCloser.Close()
}
