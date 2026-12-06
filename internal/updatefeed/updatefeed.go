// Package updatefeed reads and checks the update feed of the Mac app: the
// update-<platform>.json manifests and the signed archives that `mygo build`
// writes and that the app's updater (mygo.Updater) installs.
//
// The app checks the same things itself before it replaces its bundle. This
// package lets the release script check them from the outside, as the app
// will see them, before and after publishing: which version is live, and that
// its archive and deltas download with the size and signature the manifest
// gives. It follows mygo's formats (internal/update in mygo) without
// importing them, as they are internal to mygo.
package updatefeed

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// MaxManifestSize and MaxArchiveSize are mygo's limits: an app refuses a
// larger manifest or archive.
const (
	MaxManifestSize = 1 << 20
	MaxArchiveSize  = 2 << 30
)

// ErrNotPublished is returned by Fetch when the feed has no manifest yet.
var ErrNotPublished = errors.New("updatefeed: no version is published")

// Manifest is update-<platform>.json.
type Manifest struct {
	Version   string    `json:"version"`
	Notes     string    `json:"notes,omitempty"`
	Date      string    `json:"date,omitempty"`
	URL       string    `json:"url"`
	Size      int64     `json:"size"`
	Signature string    `json:"signature"`
	Deltas    []Delta   `json:"deltas,omitempty"`
	Previous  []Archive `json:"previous,omitempty"`
}

// Delta updates version From with a smaller download, signed like the archive.
type Delta struct {
	From      string `json:"from"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

// Archive is the archive of an earlier version, which later builds make
// deltas from.
type Archive struct {
	Version   string `json:"version"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

// ManifestURL is the manifest of platform (such as darwin-arm64) in the feed
// directory base, updates.url of mygo.json.
func ManifestURL(base, platform string) string {
	return strings.TrimSuffix(base, "/") + "/" + url.PathEscape("update-"+platform+".json")
}

// ParsePublicKey reads updates.publicKey of mygo.json, a base64 Ed25519 key.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("updatefeed: the public key is not a base64 Ed25519 key")
	}
	return ed25519.PublicKey(b), nil
}

// Sign signs the SHA-256 digest of an archive as mygo build does.
func Sign(key ed25519.PrivateKey, digest []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, digest))
}

// Verify checks the signature of the SHA-256 digest of an archive, as the app
// does before it installs it.
func Verify(pub ed25519.PublicKey, digest []byte, signature string) error {
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || !ed25519.Verify(pub, digest, sig) {
		return errors.New("not signed with the app's key")
	}
	return nil
}

// Fetch reads the manifest at manifestURL. A feed without one (HTTP 404 or
// 403, which R2 and S3 give for a missing object) is ErrNotPublished.
func Fetch(ctx context.Context, client *http.Client, manifestURL string) (Manifest, error) {
	body, err := get(ctx, client, manifestURL)
	if err != nil {
		return Manifest{}, err
	}
	defer body.Close()
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(body, MaxManifestSize)).Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("updatefeed: %s: %w", manifestURL, err)
	}
	if m.Version == "" || m.URL == "" || m.Signature == "" || m.Size <= 0 {
		return Manifest{}, fmt.Errorf("updatefeed: %s: incomplete manifest", manifestURL)
	}
	return m, nil
}

// VerifyFiles downloads the archive and every delta of m, and checks that
// each has the size and signature m gives: what an installed app checks
// before it installs the update.
func VerifyFiles(ctx context.Context, client *http.Client, m Manifest, pub ed25519.PublicKey) error {
	if m.Size > MaxArchiveSize {
		return fmt.Errorf("updatefeed: archive of %d bytes is larger than apps accept", m.Size)
	}
	if err := verifyFile(ctx, client, m.URL, m.Size, m.Signature, pub); err != nil {
		return err
	}
	for _, d := range m.Deltas {
		if err := verifyFile(ctx, client, d.URL, d.Size, d.Signature, pub); err != nil {
			return fmt.Errorf("delta from %s: %w", d.From, err)
		}
	}
	return nil
}

func verifyFile(ctx context.Context, client *http.Client, u string, size int64, signature string, pub ed25519.PublicKey) error {
	if !strings.HasPrefix(u, "https://") && !loopback(u) {
		return fmt.Errorf("updatefeed: %s is not an https URL", u)
	}
	body, err := get(ctx, client, u)
	if err != nil {
		return err
	}
	defer body.Close()
	sum := sha256.New()
	n, err := io.Copy(sum, io.LimitReader(body, size+1))
	if err != nil {
		return fmt.Errorf("updatefeed: %s: %w", u, err)
	}
	if n != size {
		return fmt.Errorf("updatefeed: %s has %d bytes, the manifest says %d", u, n, size)
	}
	if err := Verify(pub, sum.Sum(nil), signature); err != nil {
		return fmt.Errorf("updatefeed: %s is %w", u, err)
	}
	return nil
}

// loopback reports whether u is on this machine, which tests serve over HTTP.
func loopback(u string) bool {
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "http" {
		return false
	}
	h := p.Hostname()
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func get(ctx context.Context, client *http.Client, u string) (io.ReadCloser, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	// The manifest changes with every release: past any cache.
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("updatefeed: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden {
		resp.Body.Close()
		return nil, fmt.Errorf("%w: %s gives %s", ErrNotPublished, u, resp.Status)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("updatefeed: GET %s: %s", u, resp.Status)
	}
	return resp.Body, nil
}

// Compare compares versions such as 1.2.3 and 1.3.0-beta.1 exactly as mygo's
// updater does (semantic versioning): numbers numerically, a prerelease before its
// release. It returns -1, 0 or 1. Adapted from mygo's internal/update
// (MIT License, Copyright (c) 2026 MyGo contributors), so that the release
// script and the app agree on what is newer.
func Compare(a, b string) int {
	a, b = strings.TrimPrefix(a, "v"), strings.TrimPrefix(b, "v")
	a, _, _ = strings.Cut(a, "+")
	b, _, _ = strings.Cut(b, "+")
	ac, apre, _ := strings.Cut(a, "-")
	bc, bpre, _ := strings.Cut(b, "-")
	if c := compareFields(ac, bc); c != 0 {
		return c
	}
	switch {
	case apre == bpre:
		return 0
	case apre == "":
		return 1
	case bpre == "":
		return -1
	}
	return compareFields(apre, bpre)
}

func compareFields(a, b string) int {
	af, bf := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(af) || i < len(bf); i++ {
		var x, y string
		if i < len(af) {
			x = af[i]
		}
		if i < len(bf) {
			y = bf[i]
		}
		xn, xerr := strconv.Atoi(x)
		yn, yerr := strconv.Atoi(y)
		switch {
		case x == y:
			continue
		case x == "":
			return -1
		case y == "":
			return 1
		case xerr == nil && yerr == nil:
			if xn < yn {
				return -1
			}
			if xn > yn {
				return 1
			}
		case xerr == nil:
			return -1 // numbers sort before words
		case yerr == nil:
			return 1
		default:
			return strings.Compare(x, y)
		}
	}
	return 0
}
