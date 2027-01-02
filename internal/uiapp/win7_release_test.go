package uiapp

import (
	"encoding/json"
	"io"
	"os"
	"testing"

	"anyremote/internal/updatefeed"
)

// Run against the public release before changing the website downloads.
func TestWin7PublishedFeed(t *testing.T) {
	if os.Getenv("SNOWREMOTE_VERIFY_WIN7_106") != "1" {
		t.Skip("live release check")
	}
	s := newReleaseSource()
	ctx := t.Context()
	pub, err := updatefeed.ParsePublicKey(updateCachePublicKey)
	if err != nil {
		t.Fatal(err)
	}
	body, err := s.get(ctx, s.release+"latest/download/latest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, updatefeed.MaxManifestSize+1))
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"386", "amd64"} {
		t.Run(arch, func(t *testing.T) {
			r, err := s.stableDescriptor(ctx, data, "win7-"+arch)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			var m updatefeed.Manifest
			if err := json.NewDecoder(r).Decode(&m); err != nil {
				t.Fatal(err)
			}
			if m.Version != "1.0.6" || m.URL != s.release+"download/win7-v1.0.6/snowremote-1.0.6-win7-"+arch+".tar.gz" {
				t.Fatal("wrong update target")
			}
			if err := updatefeed.VerifyFiles(ctx, s.client, m, pub); err != nil {
				t.Fatal(err)
			}
		})
	}
}
