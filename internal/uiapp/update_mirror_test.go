package uiapp

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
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
	const descriptor = `{"version":"1.0.5","url":"https://example.org/archive","size":20,"signature":"example"}`
	mux.HandleFunc("/latest/download/latest.json", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"schema":1,"releases":[{"tag":"v1.0.5","prerelease":false,"updates":{"%s-%s":%s}}]}`, runtime.GOOS, runtime.GOARCH, descriptor)
	})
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
	check(false, descriptor)
	check(true, descriptor)
	mux.HandleFunc("/download/canary/"+name, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "canary") })
	check(true, "canary")
	check(false, descriptor)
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

func TestDesktopManifestRejectsInvalidFeed(t *testing.T) {
	for _, bad := range []string{
		`{}`, `{"schema":1,"releases":[{"tag":"v1.0.4","prerelease":false}]}`,
		`{"schema":1,"releases":[{"tag":"v1","prerelease":true,"updates":{"linux-amd64":{"version":"1","url":"x","signature":"s","size":1}}}]}`,
		`{"schema":1,"releases":[{"tag":"v2","prerelease":false,"updates":{"linux-amd64":{"version":"1","url":"x","signature":"s","size":1}}}]}`,
		`{"schema":1,"releases":[{"tag":"v1","prerelease":false,"updates":{"linux-amd64":{"version":"1","url":"x","size":1}}}]}`,
	} {
		if _, err := desktopManifest([]byte(bad), "linux-amd64"); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestWin7StableChannel(t *testing.T) {
	const old = `{"schema":1,"releases":[{"tag":"v1.0.6","prerelease":false,"updates":{}}]}`
	for _, arch := range []string{"386", "amd64"} {
		platform := "win7-" + arch
		feed := func(v string) []byte {
			return []byte(fmt.Sprintf(`{"schema":1,"releases":[{"tag":"v%s","prerelease":false,"updates":{"%s":{"version":"%s","url":"https://example.org/%s","signature":"test","size":12}}}]}`, v, platform, v, platform))
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/download/win7-v1.0.6/latest.json" {
				http.NotFound(w, r)
				return
			}
			w.Write(feed("1.0.6"))
		}))
		s := newReleaseSource()
		s.release = srv.URL + "/"
		for v, data := range map[string][]byte{"1.0.6": []byte(old), "1.0.7": feed("1.0.7")} {
			body, err := s.stableDescriptor(t.Context(), data, platform)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := io.ReadAll(body)
			body.Close()
			if err != nil || !strings.Contains(string(raw), v) || !strings.Contains(string(raw), platform) {
				t.Fatalf("unexpected %s", raw)
			}
		}
		if _, err := s.stableDescriptor(t.Context(), feed("1.0.7"), "windows-amd64"); err == nil {
			t.Fatal("wrong platform accepted")
		}
		srv.Close()
	}
}
