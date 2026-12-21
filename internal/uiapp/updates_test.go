package uiapp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestRelaunchArgs(t *testing.T) {
	got := relaunchArgs([]string{"-no-local-host", "-install-update", "--install-update=true", "-updated-from=1.0.0", "-hidden", "-connect", "mac:7890"}, "1.0.1")
	want := []string{"-no-local-host", "-connect", "mac:7890", "-updated-from=1.0.1"}
	if !slices.Equal(got, want) {
		t.Fatalf("relaunchArgs = %q, want %q", got, want)
	}
}

// feedDir finds the manifest of this platform and the files the manifest
// names by base name, in a folder or behind an http URL.
func TestFeedDir(t *testing.T) {
	dir := t.TempDir()
	manifest := "update-" + runtime.GOOS + "-" + runtime.GOARCH + ".json"
	os.WriteFile(filepath.Join(dir, manifest), []byte(`{"version":"9.9.9"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "anyremote-9.9.9-darwin-arm64.tar.gz"), []byte("archive"), 0o644)
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	for _, src := range []feedDir{feedDir(dir), feedDir(srv.URL), feedDir(srv.URL + "/")} {
		read := func(open func() (io.ReadCloser, error)) string {
			t.Helper()
			r, err := open()
			if err != nil {
				t.Fatalf("%s: %v", src, err)
			}
			defer r.Close()
			b, _ := io.ReadAll(r)
			return string(b)
		}
		if got := read(func() (io.ReadCloser, error) { return src.Manifest(context.Background(), false) }); got != `{"version":"9.9.9"}` {
			t.Errorf("%s: manifest = %q", src, got)
		}
		// The manifest names the published URL; the file comes from the feed.
		got := read(func() (io.ReadCloser, error) {
			return src.Open(context.Background(), "https://dl.0oq.net/anyremote/anyremote-9.9.9-darwin-arm64.tar.gz")
		})
		if got != "archive" {
			t.Errorf("%s: archive = %q", src, got)
		}
		if _, err := src.Open(context.Background(), "https://dl.0oq.net/anyremote/missing.delta"); err == nil {
			t.Errorf("%s: a missing file opened", src)
		}
	}
}
