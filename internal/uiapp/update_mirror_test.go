package uiapp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMirrorSource(t *testing.T) {
	manifest := "update-" + runtime.GOOS + "-" + runtime.GOARCH + ".json"
	var mu sync.Mutex
	var hits []string
	mirrorUp := true
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, "mirror "+r.URL.Path)
		up := mirrorUp
		mu.Unlock()
		switch {
		case !up:
			http.Error(w, "down", http.StatusBadGateway)
		case r.URL.Path == "/anyremote/latest/"+manifest:
			io.WriteString(w, "mirror manifest")
		case r.URL.Path == "/anyremote/download/v1.0.2/app.tar.gz":
			io.WriteString(w, "mirror archive")
		default:
			http.NotFound(w, r)
		}
	}))
	defer mirror.Close()
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, "github "+r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/SuInk/anyremote-releases/releases/latest/download/" + manifest:
			io.WriteString(w, "github manifest")
		case "/SuInk/anyremote-releases/releases/download/v1.0.2/app.tar.gz", "/SuInk/anyremote-releases/releases/download/v1.0.2/only-on-github.delta":
			io.WriteString(w, "github "+r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		default:
			http.NotFound(w, r)
		}
	}))
	defer github.Close()

	s := newMirrorSource()
	s.mirror = mirror.URL + "/anyremote"
	s.release = github.URL + "/SuInk/anyremote-releases/releases/"
	ctx := context.Background()
	read := func(r io.ReadCloser, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		b, _ := io.ReadAll(r)
		return string(b)
	}
	archive := s.release + "download/v1.0.2/app.tar.gz"

	if got := read(s.Manifest(ctx, false)); got != "mirror manifest" {
		t.Errorf("manifest = %q", got)
	}
	if got := read(s.Open(ctx, archive)); got != "mirror archive" {
		t.Errorf("archive = %q", got)
	}
	// What the mirror lacks comes from GitHub.
	if got := read(s.Open(ctx, s.release+"download/v1.0.2/only-on-github.delta")); got != "github only-on-github.delta" {
		t.Errorf("delta = %q", got)
	}
	// With the mirror down, everything comes from GitHub.
	mu.Lock()
	mirrorUp = false
	mu.Unlock()
	if got := read(s.Manifest(ctx, false)); got != "github manifest" {
		t.Errorf("manifest, mirror down = %q", got)
	}
	if got := read(s.Open(ctx, archive)); got != "github app.tar.gz" {
		t.Errorf("archive, mirror down = %q", got)
	}
	if _, err := s.Open(ctx, s.release+"download/v1.0.2/missing"); err == nil {
		t.Error("a missing file opened")
	}
	// URLs that aren't the release's are read as they are.
	if got := read(s.Open(ctx, github.URL+"/SuInk/anyremote-releases/releases/download/v1.0.2/app.tar.gz")); got != "github app.tar.gz" {
		t.Errorf("plain URL = %q", got)
	}
}

// A body that stops sending is given up rather than waited on forever.
func TestMirrorSourceStall(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		io.WriteString(w, "part")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	s := newMirrorSource()
	s.stall = 200 * time.Millisecond
	r, err := s.get(context.Background(), srv.URL+"/x")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	start := time.Now()
	if _, err := io.ReadAll(r); err == nil {
		t.Fatal("a stalled body read to the end")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("gave up after %v", d)
	}
}

// The 测试版 channel reads the canary release's manifest, from the mirror first.
func TestMirrorSourceCanary(t *testing.T) {
	manifest := "update-" + runtime.GOOS + "-" + runtime.GOARCH + ".json"
	mirrorUp := true
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mirrorUp && r.URL.Path == "/anyremote/canary/"+manifest {
			io.WriteString(w, "mirror canary")
			return
		}
		http.Error(w, "no", http.StatusBadGateway)
	}))
	defer mirror.Close()
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/SuInk/anyremote-releases/releases/download/canary/"+manifest {
			io.WriteString(w, "github canary")
			return
		}
		http.NotFound(w, r)
	}))
	defer github.Close()
	s := newMirrorSource()
	s.mirror = mirror.URL + "/anyremote"
	s.release = github.URL + "/SuInk/anyremote-releases/releases/"
	for _, want := range []string{"mirror canary", "github canary"} {
		r, err := s.Manifest(context.Background(), true)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		r.Close()
		if string(b) != want {
			t.Fatalf("got %q, want %q", b, want)
		}
		mirrorUp = false
	}
}
