package tailnet

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tailscale.com/tailcfg"
	"tailscale.com/tstest/integration/testcontrol"
)

// controlServer is a control server where a person has to sign in, as at Tailscale's and Headscale's.
func controlServer(t *testing.T) *testcontrol.Server {
	t.Helper()
	c := &testcontrol.Server{RequireAuth: true, DERPMap: &tailcfg.DERPMap{Regions: map[tailcfg.DERPRegionID]*tailcfg.DERPRegion{}}}
	c.HTTPTestServer = httptest.NewUnstartedServer(c)
	c.HTTPTestServer.Start()
	t.Cleanup(c.HTTPTestServer.Close)
	return c
}

// waitState waits for the node to be at control: signed in (StateRunning), or with a page to sign in at.
// There is no relay here, so a node that is signed in goes no further than starting.
func waitState(t *testing.T, control string, want State) Status {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		st := Current()
		signedIn := (st.State == StateRunning || st.State == StateStarting) && st.Login != ""
		if st.ControlURL == control && (want == StateRunning && signedIn || st.State == want && st.AuthURL != "") {
			return st
		}
	}
	t.Fatalf("not %s at %s: %+v", want, control, Current())
	return Status{}
}

// An account signed in to once stays so while another is used, or was only about to be added.
func TestAccounts(t *testing.T) {
	first, second := controlServer(t), controlServer(t)
	one, two := first.HTTPTestServer.URL, second.HTTPTestServer.URL
	root := filepath.Join(t.TempDir(), "tailnet")
	a := OpenAccounts(root, "phone")
	defer Watch(func(st Status) { a.Note(st) })()
	defer Stop()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	accounts := func(want int, active string) []Account {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			list, now := a.List()
			if len(list) == want && now == active {
				return list
			}
			if time.Now().After(end) {
				t.Fatalf("accounts %+v, using %q; want %d, using %q", list, now, want, active)
			}
		}
	}

	check(a.Start(one))
	st := waitState(t, one, StateNeedsLogin)
	accounts(0, "")
	if !first.CompleteAuth(st.AuthURL) {
		t.Fatal("sign-in page unknown")
	}
	waitState(t, one, StateRunning)
	if l := accounts(1, "1"); l[0].Login == "" {
		t.Fatalf("whose account it is isn't known: %+v", l[0])
	}

	// Begun and given up: back to the first, with no sign-in.
	check(a.Add(two))
	waitState(t, two, StateNeedsLogin)
	accounts(1, "")
	check(a.Cancel())
	waitState(t, one, StateRunning)
	accounts(1, "1")
	if dirs, _ := filepath.Glob(root + "-*[0-9a-f]"); len(dirs) != 0 {
		t.Errorf("the sign-in given up left %v", dirs)
	}

	check(a.Add(two + "/"))
	st = waitState(t, two, StateNeedsLogin)
	if !second.CompleteAuth(st.AuthURL) {
		t.Fatal("sign-in page unknown")
	}
	waitState(t, two, StateRunning)
	list, active := a.List()
	for end := time.Now().Add(5 * time.Second); len(list) < 2 && time.Now().Before(end); list, active = a.List() {
		time.Sleep(20 * time.Millisecond)
	}
	if len(list) != 2 || active != list[1].ID {
		t.Fatalf("after adding: %+v, using %q", list, active)
	}
	other := active

	// To and fro, and after the app was closed.
	check(a.Use("1"))
	waitState(t, one, StateRunning)
	check(a.Use(other))
	waitState(t, two, StateRunning)
	Stop()
	a = OpenAccounts(root, "phone")
	check(a.Start(""))
	waitState(t, two, StateRunning)
	accounts(2, other)

	// One not in use goes and the one in use stays; then the last goes too.
	check(a.Remove("1"))
	waitState(t, two, StateRunning)
	accounts(1, other)
	check(a.Remove(other))
	accounts(0, "")
	if _, err := os.Stat(a.dir(other)); err == nil {
		t.Error("its keys are still there")
	}
}
