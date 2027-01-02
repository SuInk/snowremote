package uiapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"sync"
	"time"

	"anyremote/internal/updatefeed"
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

func updatePlatform() string {
	if Windows7Build() {
		return "win7-" + runtime.GOARCH
	}
	return runtime.GOOS + "-" + runtime.GOARCH
}

// Only signed manifests enter the updater. Numbered CI prereleases are
// manual downloads. Without a signed canary, offer the stable build.
func (s *releaseSource) Manifest(ctx context.Context, pre bool) (io.ReadCloser, error) {
	name := "update-" + updatePlatform() + ".json"
	if pre && !Windows7Build() {
		if body, err := s.get(ctx, s.release+"download/canary/"+name); err == nil {
			return body, nil
		}
	}
	body, err := s.get(ctx, s.release+"latest/download/latest.json")
	if err != nil {
		return nil, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, updatefeed.MaxManifestSize+1))
	if err != nil {
		return nil, err
	}
	return s.stableDescriptor(ctx, data, updatePlatform())
}

// The original v1.0.6 manifest predates Win7. Later versions provide both
// Win7 descriptors in the normal feed. Never use a Windows 10 archive.
func (s *releaseSource) stableDescriptor(ctx context.Context, data []byte, platform string) (io.ReadCloser, error) {
	body, err := desktopManifest(data, platform)
	if err == nil || (platform != "win7-386" && platform != "win7-amd64") {
		return body, err
	}
	var feed struct {
		Schema   int
		Releases []struct {
			Tag     string
			Updates map[string]json.RawMessage
		}
	}
	if len(data) > updatefeed.MaxManifestSize || json.Unmarshal(data, &feed) != nil || feed.Schema != 1 || len(feed.Releases) != 1 || feed.Releases[0].Tag != "v1.0.6" || feed.Releases[0].Updates[platform] != nil {
		return nil, err
	}
	base, err := s.get(ctx, s.release+"download/win7-v1.0.6/latest.json")
	if err != nil {
		return nil, err
	}
	defer base.Close()
	raw, err := io.ReadAll(io.LimitReader(base, updatefeed.MaxManifestSize+1))
	if err != nil {
		return nil, err
	}
	return desktopManifest(raw, platform)
}

// Extract the signed archive descriptor used by MyGo. Installer hashes
// are for manual downloads and cannot replace the archive signature.
func desktopManifest(data []byte, platform string) (io.ReadCloser, error) {
	var feed struct {
		Schema   int
		Releases []struct {
			Tag        string
			Prerelease *bool
			Updates    map[string]json.RawMessage
		}
	}
	if len(data) > updatefeed.MaxManifestSize || json.Unmarshal(data, &feed) != nil || feed.Schema != 1 || len(feed.Releases) != 1 {
		return nil, errors.New("invalid SnowRemote latest.json")
	}
	r := feed.Releases[0]
	raw := r.Updates[platform]
	var m updatefeed.Manifest
	if r.Prerelease == nil || *r.Prerelease || json.Unmarshal(raw, &m) != nil || m.Version == "" || r.Tag != "v"+m.Version || m.Size <= 0 || m.Size > updatefeed.MaxArchiveSize || m.Signature == "" || m.URL == "" {
		return nil, fmt.Errorf("invalid signed update for %s in %s", platform, r.Tag)
	}
	return io.NopCloser(bytes.NewReader(raw)), nil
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
