package account

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The desktop and mobile apps use the same daily throttle. Keep it apart
// from the session and pairing files so even a signed-in report has no keys
// or identifiers shared with those features.
type activityState struct {
	Service  string `json:"service"`
	Install  string `json:"install"`
	Day      int    `json:"day"`
	SignedIn bool   `json:"signed_in"`
}

// Do not queue reports behind a slow or offline request. A sign-in can
// supersede an in-flight signed-out report, never the reverse.
type activityFlight struct {
	signedIn bool
	cancel   context.CancelFunc
}

var activityMu sync.Mutex
var activityFlights = make(map[string]*activityFlight)

// ReportActivity schedules a best-effort report on app open, foreground or
// sign-in. The caller checks the local privacy preference first.
func ReportActivity(dir, service, platform, version string, signedIn bool) {
	u, err := url.Parse(service)
	if dir == "" || !versionPattern.MatchString(version) || err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return
	}
	client := &Client{BaseURL: strings.TrimRight(service, "/"), HTTP: &http.Client{
		Timeout:       8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	client.startActivity(dir, platform, version, signedIn)
}

func (c *Client) startActivity(dir, platform, version string, signedIn bool) {
	activityMu.Lock()
	defer activityMu.Unlock()
	if prior := activityFlights[dir]; prior != nil {
		if prior.signedIn || !signedIn {
			return
		}
		prior.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	flight := &activityFlight{signedIn: signedIn, cancel: cancel}
	activityFlights[dir] = flight
	go func() {
		defer cancel()
		c.reportActivity(ctx, dir, platform, version, signedIn, ActivityDay(time.Now()))
		activityMu.Lock()
		if activityFlights[dir] == flight {
			delete(activityFlights, dir)
		}
		activityMu.Unlock()
	}()
}

// Only the small local state read/write needs serialization. Never wait
// on an HTTP request to read the ID or to set a privacy preference.
var activityFileMu sync.Mutex

func (c *Client) reportActivity(ctx context.Context, dir, platform, version string, signedIn bool, day int) {
	path := filepath.Join(dir, "activity.json")
	state, ok := c.loadActivity(path)
	if !ok || ctx.Err() != nil || (state.Day == day && (state.SignedIn || !signedIn)) {
		return
	}
	req := activityReport{Install: state.Install, Platform: platform, Version: version, SignedIn: &signedIn}
	var out struct {
		OK bool `json:"ok"`
	}
	if c.call(ctx, http.MethodPost, "/v1/activity", "", req, &out) == nil && out.OK {
		activityFileMu.Lock()
		defer activityFileMu.Unlock()
		if ctx.Err() == nil {
			state.Day, state.SignedIn = day, signedIn
			state.save(path)
		}
	}
}

func (c *Client) loadActivity(path string) (activityState, bool) {
	activityFileMu.Lock()
	defer activityFileMu.Unlock()
	var state activityState
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return state, false
	}
	if json.Unmarshal(data, &state) == nil && MigrateService(state.Service) == c.BaseURL && installPattern.MatchString(state.Install) {
		state.Service = c.BaseURL
		return state, true
	}
	var id [16]byte
	rand.Read(id[:])
	state = activityState{Install: hex.EncodeToString(id[:]), Service: c.BaseURL}
	// Persist before sending so an offline retry uses the same ID.
	return state, state.save(path)
}

func (s activityState) save(path string) bool {
	raw, _ := json.Marshal(s)
	f, err := os.CreateTemp(filepath.Dir(path), ".activity-*")
	if err != nil {
		return false
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	return f.Close() == nil && err == nil && os.Rename(f.Name(), path) == nil
}
