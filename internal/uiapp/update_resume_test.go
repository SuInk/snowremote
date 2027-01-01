package uiapp

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/updatefeed"
)

func TestUpdateResume(t *testing.T) {
	for _, mode := range []string{"resume", "ignored", "wrong-range", "rejected", "replaced", "corrupt", "concurrent"} {
		t.Run(mode, func(t *testing.T) {
			pub, key, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			const data = "signed archive"
			digest := sha256.Sum256([]byte(data))
			m := updatefeed.Manifest{Version: "9.0.0", Size: int64(len(data)), Signature: updatefeed.Sign(key, digest[:])}
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/download/v9/app" {
					manifest := m
					if mode == "replaced" && requests.Load() == 0 {
						old := sha256.Sum256([]byte("older archive!"))
						manifest.Signature = updatefeed.Sign(key, old[:])
					}
					json.NewEncoder(w).Encode(map[string]any{
						"schema": 1, "releases": []any{map[string]any{
							"tag": "v" + manifest.Version, "prerelease": false,
							"updates": map[string]any{runtime.GOOS + "-" + runtime.GOARCH: manifest},
						}},
					})
					return
				}
				n := requests.Add(1)
				if n == 1 && mode != "concurrent" {
					w.Header().Set("Content-Length", fmt.Sprint(len(data)))
					if mode == "replaced" {
						io.WriteString(w, "older ")
					} else {
						io.WriteString(w, data[:6])
					}
					return
				}
				if n == 2 && mode != "concurrent" && mode != "replaced" {
					if got := r.Header.Get("Range"); got != "bytes=6-" {
						t.Errorf("Range = %q", got)
					}
					if mode == "rejected" {
						w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
						return
					}
					if mode != "ignored" {
						start := 6
						if mode == "wrong-range" {
							start = 5
						}
						w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
						w.WriteHeader(http.StatusPartialContent)
						if mode == "corrupt" {
							io.WriteString(w, "xxxxxxxx")
							return
						}
						io.WriteString(w, data[start:])
						return
					}
				} else if r.Header.Get("Range") != "" {
					t.Error("unexpected range")
				}
				io.WriteString(w, data)
			}))
			defer srv.Close()
			m.URL = srv.URL + "/download/v9/app"
			dir := t.TempDir()
			start := func() *cachedUpdateSource {
				mirror := newReleaseSource()
				mirror.release = srv.URL + "/"
				src := cacheUpdates(mirror)
				src.dir, src.pub = dir, pub
				body, err := src.Manifest(t.Context(), false)
				if err != nil {
					t.Fatal(err)
				}
				body.Close()
				return src
			}
			read := func(src *cachedUpdateSource) (string, error) {
				body, err := src.Open(t.Context(), m.URL)
				if err != nil {
					return "", err
				}
				b, err := io.ReadAll(body)
				body.Close()
				return string(b), err
			}
			want := int32(2)
			if mode == "concurrent" {
				first, second := start(), start()
				body, err := first.Open(t.Context(), m.URL)
				if err != nil {
					t.Fatal(err)
				}
				defer body.Close()
				ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
				defer cancel()
				if other, err := second.Open(ctx, m.URL); err != context.DeadlineExceeded {
					if other != nil {
						other.Close()
					}
					t.Fatalf("second instance did not wait: %v", err)
				}
				if _, err = io.Copy(io.Discard, body); err != nil {
					t.Fatal(err)
				}
				body.Close()
				want = 1
			} else {
				prefix := data[:6]
				if mode == "replaced" {
					prefix = "older "
				}
				if got, err := read(start()); err == nil || got != prefix {
					t.Fatalf("interrupted: %q %v", got, err)
				}
				if mode == "corrupt" {
					if got, _ := read(start()); got == data {
						t.Fatal("expected corrupted response")
					}
					want = 3
				}
				if mode == "wrong-range" || mode == "rejected" {
					want = 3
				}
			}
			for range 2 {
				if got, err := read(start()); err != nil || got != data {
					t.Fatalf("read: %q %v", got, err)
				}
			}
			if got := requests.Load(); got != want {
				t.Fatalf("requests: got %d want %d", got, want)
			}
		})
	}
}
