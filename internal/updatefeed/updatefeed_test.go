package updatefeed

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// feed serves a manifest and its files like the bucket behind dl.snowremote.com.
type feed struct {
	srv   *httptest.Server
	mu    sync.Mutex
	files map[string][]byte
	key   ed25519.PrivateKey
	pub   ed25519.PublicKey
}

func newFeed(t *testing.T) *feed {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f := &feed{files: map[string][]byte{}, key: key, pub: pub}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		b, ok := f.files[r.URL.Path]
		f.mu.Unlock()
		if !ok {
			// R2 answers a missing object of a public bucket with 404.
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *feed) put(path string, b []byte) {
	f.mu.Lock()
	f.files[path] = b
	f.mu.Unlock()
}

// publish puts a signed archive of version and its manifest, as mygo build
// -upload does, and returns the manifest.
func (f *feed) publish(t *testing.T, version string, archive []byte) Manifest {
	t.Helper()
	sum := sha256.Sum256(archive)
	name := "/anyremote/anyremote-" + version + "-darwin-arm64.tar.gz"
	f.put(name, archive)
	m := Manifest{Version: version, URL: f.srv.URL + name, Size: int64(len(archive)), Signature: Sign(f.key, sum[:])}
	b, _ := json.Marshal(m)
	f.put("/anyremote/update-darwin-arm64.json", b)
	return m
}

func (f *feed) manifestURL() string { return ManifestURL(f.srv.URL+"/anyremote", "darwin-arm64") }

func TestFetchNotPublished(t *testing.T) {
	f := newFeed(t)
	_, err := Fetch(context.Background(), nil, f.manifestURL())
	if !errors.Is(err, ErrNotPublished) {
		t.Fatalf("Fetch of an empty feed: %v, want ErrNotPublished", err)
	}
}

func TestFetchAndVerify(t *testing.T) {
	f := newFeed(t)
	want := f.publish(t, "1.0.2", []byte("the app bundle, tarred"))
	m, err := Fetch(context.Background(), nil, f.manifestURL())
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "1.0.2" || m.URL != want.URL || m.Size != want.Size {
		t.Fatalf("Fetch = %+v, want %+v", m, want)
	}
	if err := VerifyFiles(context.Background(), nil, m, f.pub); err != nil {
		t.Fatalf("VerifyFiles of a good release: %v", err)
	}
}

func TestVerifyRejectsTamperedArchive(t *testing.T) {
	f := newFeed(t)
	m := f.publish(t, "1.0.2", []byte("the app bundle, tarred"))
	// Same size, other bytes: only the signature tells.
	f.put(strings.TrimPrefix(m.URL, f.srv.URL), []byte("the app bundle, TARRED"))
	err := VerifyFiles(context.Background(), nil, m, f.pub)
	if err == nil || !strings.Contains(err.Error(), "not signed") {
		t.Fatalf("VerifyFiles of a tampered archive: %v, want a signature error", err)
	}
}

func TestVerifyRejectsOtherKey(t *testing.T) {
	f := newFeed(t)
	m := f.publish(t, "1.0.2", []byte("archive"))
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if err := VerifyFiles(context.Background(), nil, m, other); err == nil {
		t.Fatal("VerifyFiles accepted an archive signed with another key")
	}
}

func TestVerifyRejectsWrongSize(t *testing.T) {
	f := newFeed(t)
	m := f.publish(t, "1.0.2", []byte("archive"))
	f.put(strings.TrimPrefix(m.URL, f.srv.URL), []byte("archive plus more"))
	err := VerifyFiles(context.Background(), nil, m, f.pub)
	if err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Fatalf("VerifyFiles of a longer archive: %v, want a size error", err)
	}
}

func TestVerifyChecksDeltas(t *testing.T) {
	f := newFeed(t)
	m := f.publish(t, "1.0.2", []byte("archive"))
	delta := []byte("delta from 1.0.1")
	sum := sha256.Sum256(delta)
	f.put("/anyremote/d.delta", delta)
	m.Deltas = []Delta{{From: "1.0.1", URL: f.srv.URL + "/anyremote/d.delta", Size: int64(len(delta)), Signature: Sign(f.key, sum[:])}}
	if err := VerifyFiles(context.Background(), nil, m, f.pub); err != nil {
		t.Fatalf("VerifyFiles with a good delta: %v", err)
	}
	f.put("/anyremote/d.delta", []byte("delta from 1.0.X"))
	if err := VerifyFiles(context.Background(), nil, m, f.pub); err == nil || !strings.Contains(err.Error(), "1.0.1") {
		t.Fatalf("VerifyFiles with a bad delta: %v, want an error naming it", err)
	}
}

func TestVerifyMissingArchive(t *testing.T) {
	f := newFeed(t)
	m := f.publish(t, "1.0.2", []byte("archive"))
	f.mu.Lock()
	delete(f.files, strings.TrimPrefix(m.URL, f.srv.URL))
	f.mu.Unlock()
	if err := VerifyFiles(context.Background(), nil, m, f.pub); err == nil {
		t.Fatal("VerifyFiles passed with the archive missing")
	}
}

func TestVerifyRefusesPlainHTTP(t *testing.T) {
	m := Manifest{Version: "1.0.2", URL: "http://dl.snowremote.com/anyremote/a.tar.gz", Size: 1, Signature: "x"}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	if err := VerifyFiles(context.Background(), nil, m, pub); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("VerifyFiles of an http URL: %v", err)
	}
}

func TestFetchIncompleteManifest(t *testing.T) {
	f := newFeed(t)
	f.put("/anyremote/update-darwin-arm64.json", []byte(`{"version":"1.0.2"}`))
	if _, err := Fetch(context.Background(), nil, f.manifestURL()); err == nil {
		t.Fatal("Fetch accepted a manifest without archive")
	}
}

func TestParsePublicKey(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	got, err := ParsePublicKey(base64.StdEncoding.EncodeToString(pub))
	if err != nil || !got.Equal(pub) {
		t.Fatalf("ParsePublicKey = %v, %v", got, err)
	}
	if _, err := ParsePublicKey("c2hvcnQ="); err == nil {
		t.Fatal("ParsePublicKey accepted a short key")
	}
}

func TestManifestURL(t *testing.T) {
	if got := ManifestURL("https://dl.snowremote.com/anyremote/", "darwin-arm64"); got != "https://dl.snowremote.com/anyremote/update-darwin-arm64.json" {
		t.Fatalf("ManifestURL = %q", got)
	}
}

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.0.1", "1.0.1", 0},
		{"1.0.2", "1.0.1", 1},
		{"1.0.10", "1.0.9", 1},
		{"v1.2.0", "1.2.0", 0},
		{"1.3.0-beta.1", "1.3.0", -1},
		{"1.3.0-beta.2", "1.3.0-beta.10", -1},
		{"1.3.0-beta.1", "1.2.9", 1},
		{"1.0.1+build5", "1.0.1", 0},
		{"2.0.0", "10.0.0", -1},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := Compare(c.b, c.a); got != -c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}
