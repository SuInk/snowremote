package uiapp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"
)

func TestReleaseSource(t *testing.T) {
	src := newReleaseSource()
	if src.release != "https://github.com/SuInk/snowremote/releases/" {
		t.Fatal(src.release)
	}
	name := "update-" + runtime.GOOS + "-" + runtime.GOARCH + ".json"
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/"+name, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "stable") })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	src.release = srv.URL + "/"
	check := func(pre bool, want string) {
		t.Helper()
		r, err := src.Manifest(t.Context(), pre)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		b, err := io.ReadAll(r)
		if err != nil || string(b) != want {
			t.Fatalf("got %q, %v, want %q", b, err, want)
		}
	}
	check(false, "stable")
	check(true, "stable")
	mux.HandleFunc("/download/canary/"+name, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "canary") })
	check(true, "canary")
	check(false, "stable")
}

// A body that stops sending is given up rather than waited on forever.
func TestReleaseSourceStall(t *testing.T) {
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
	s := newReleaseSource()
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
