package uiapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Updates come from the GitHub releases of SuInk/anyremote-releases (updates
// in mygo.json): a public repository that holds only the signed builds, as
// magpie's magpie-releases does, so the source can stay private and
// publishing stays apart from it. GitHub's downloads are slow or time out
// from some networks, mainland China among them. dl.snowremote.com is a mirror of them on Cloudflare
// (deploy/update-mirror): the app tries it first and goes to GitHub when it
// fails. The mirror only passes the files on, and the updater checks them
// against the key built into the app, so a mirror can't make the app install
// anything that wasn't signed for it.
const (
	updateMirror  = "https://dl.snowremote.com/anyremote"
	updateRelease = "https://github.com/SuInk/anyremote-releases/releases/"
)

// mirrorSource is an UpdateSource that reads from the mirror first, then
// from GitHub.
type mirrorSource struct {
	mirror, release string
	client          *http.Client
	stall           time.Duration // a body that sends nothing for this long is given up
}

func newMirrorSource() *mirrorSource {
	return &mirrorSource{
		mirror: updateMirror, release: updateRelease, stall: time.Minute,
		client: &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       time.Minute,
		}},
	}
}

// Manifest reads the latest release's manifest of this platform; for the
// 测试版 channel (pre), that of the release tagged canary, whose manifest
// scripts/release-mac.sh replaces with that of every release it publishes,
// test build or not: it names the newest one of either.
func (s *mirrorSource) Manifest(ctx context.Context, pre bool) (io.ReadCloser, error) {
	name := "update-" + runtime.GOOS + "-" + runtime.GOARCH + ".json"
	if pre {
		return s.first(ctx, s.mirror+"/"+canaryTag+"/"+name, s.release+"download/"+canaryTag+"/"+name)
	}
	return s.first(ctx, s.mirror+"/latest/"+name, s.release+"latest/download/"+name)
}

// canaryTag is the release whose manifest the 测试版 channel reads.
const canaryTag = "canary"

// Open reads a file the manifest names: https://github.com/SuInk/anyremote-releases/releases/download/<tag>/<name>,
// which the mirror serves as <mirror>/download/<tag>/<name>.
func (s *mirrorSource) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	if rest, ok := strings.CutPrefix(rawURL, s.release+"download/"); ok && strings.Count(rest, "/") == 1 {
		return s.first(ctx, s.mirror+"/download/"+rest, rawURL)
	}
	return s.get(ctx, rawURL)
}

// first returns the first of urls that answers.
func (s *mirrorSource) first(ctx context.Context, urls ...string) (io.ReadCloser, error) {
	var errs []error
	for _, u := range urls {
		r, err := s.get(ctx, u)
		if err == nil {
			return r, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		log.Printf("updates: %v", err)
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}

func (s *mirrorSource) get(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	ctx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("GET %s: %s", rawURL, resp.Status)
	}
	return newIdleBody(resp.Body, s.stall, cancel), nil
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
