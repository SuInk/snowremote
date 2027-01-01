package account

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestActivityClient(t *testing.T) {
	dir := t.TempDir()
	requests := make(chan activityReport, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.RequestURI() != "/v1/activity" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected request")
		}
		var p activityReport
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			t.Error(err)
		}
		requests <- p
		if len(requests) == 1 {
			w.WriteHeader(503)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}))
	defer srv.Close()
	client := Client{BaseURL: srv.URL}
	for _, signed := range []bool{false, false, false, true, true, false} {
		client.reportActivity(context.Background(), dir, "mac", "0.2.19", signed, 100)
	}
	client.reportActivity(context.Background(), dir, "mac", "0.2.19", false, 101)
	if len(requests) != 4 {
		t.Fatalf("got %d requests", len(requests))
	}
	var install string
	for i := 0; i < 4; i++ {
		p := <-requests
		if i == 0 {
			install = p.Install
		}
		if !installPattern.MatchString(install) || p.Install != install || p.SignedIn == nil || *p.SignedIn != (i == 2) {
			t.Fatalf("request %d: %+v", i, p)
		}
	}
	if fi, err := os.Stat(filepath.Join(dir, "activity.json")); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm()&0077 != 0) {
		t.Fatal("installation ID file permissions")
	}
}

func TestActivityClientBoundaries(t *testing.T) {
	dir := t.TempDir()
	for _, service := range []string{"http://example.org", "https://user@example.org", "https://example.org?name=private"} {
		ReportActivity(dir, service, "mac", "1.0.0", false)
		activityMu.Lock()
		started := activityFlights[dir] != nil
		activityMu.Unlock()
		if started {
			t.Fatal("accepted a non-private endpoint")
		}
	}
	path := filepath.Join(dir, "activity.json")
	first, ok := (&Client{BaseURL: "https://one.example.org"}).loadActivity(path)
	if !ok {
		t.Fatal("no installation ID")
	}
	second, ok := (&Client{BaseURL: "https://two.example.org"}).loadActivity(path)
	if !ok || first.Install == second.Install {
		t.Fatal("installation ID shared across services")
	}
}

func TestActivityInFlight(t *testing.T) {
	dir := t.TempDir()
	requests := make(chan activityReport, 4)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p activityReport
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
			return
		}
		requests <- p
		select {
		case <-r.Context().Done():
			return
		case <-release:
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		}
	}))
	defer srv.Close()
	defer close(release)
	client := Client{BaseURL: srv.URL}
	start := func(signed bool) { client.startActivity(dir, "ios", "1.0.0", signed) }
	wait := func() activityReport {
		select {
		case p := <-requests:
			return p
		case <-time.After(5 * time.Second):
			t.Fatal("missing report")
			return activityReport{}
		}
	}
	start(false)
	guest := wait()
	start(false)
	start(true)
	login := wait()
	if *guest.SignedIn || !*login.SignedIn || guest.Install != login.Install {
		t.Fatal("sign-in did not supersede anonymous report")
	}
	start(true)
	start(false)
	activityMu.Lock()
	flight := activityFlights[dir]
	activityMu.Unlock()
	if flight == nil || !flight.signedIn {
		t.Fatal("lost pending sign-in")
	}
	// Wait for file I/O to finish before removing the temporary directory.
	flight.cancel()
	deadline := time.Now().Add(5 * time.Second)
	for {
		activityMu.Lock()
		done := activityFlights[dir] == nil
		activityMu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("activity request did not finish")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestActivityKeepsInstallationOnDomainMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "activity.json")
	old := activityState{Service: LegacyService, Install: "0123456789abcdef0123456789abcdef", Day: 100, SignedIn: true}
	if !old.save(path) {
		t.Fatal("save legacy state")
	}
	got, ok := (&Client{BaseURL: DefaultService}).loadActivity(path)
	old.Service = DefaultService
	if !ok || got != old {
		t.Fatal("domain change reset installation or daily throttle")
	}
}
