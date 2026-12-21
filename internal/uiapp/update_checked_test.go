package uiapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// 设置 shows the later of the app's own check and the update window's, and what that one found.
func TestLatestUpdateCheck(t *testing.T) {
	old, now := time.Unix(1000, 0), time.Unix(2000, 0)
	for _, c := range []struct {
		name        string
		own, window updateCheck
		found       string
		at          time.Time
	}{
		{"never", updateCheck{}, updateCheck{}, "", time.Time{}},
		{"automatic after the window", updateCheck{At: now}, updateCheck{At: old, Found: "1.1"}, "", now},
		{"waiting to be installed", updateCheck{At: now, Found: "1.2"}, updateCheck{At: old}, "1.2", now},
		{"window after automatic", updateCheck{At: old, Found: "1.1"}, updateCheck{At: now}, "", now},
		{"only the window", updateCheck{}, updateCheck{At: now, Found: "1.2"}, "1.2", now},
	} {
		if v, at := latestCheck(c.own, c.window); v != c.found || !at.Equal(c.at) {
			t.Errorf("%s: %q at %v", c.name, v, at)
		}
	}
}

// A check is remembered over a restart, but not as news once its version runs.
func TestUpdateCheckIsKept(t *testing.T) {
	mygo.App.SetPath(mygo.PathUserData, t.TempDir())
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, "") })
	t.Cleanup(func() { checkMu.Lock(); ownCheck, checkNotify = updateCheck{}, nil; checkMu.Unlock() })
	told := 0
	checkNotify = func() { told++ }
	at := time.Unix(3000, 0)
	for found, want := range map[string]string{"99.0": "99.0", shownVersion(): "", "": ""} {
		recordUpdateCheck(updateCheck{At: at, Found: found})
		ownCheck = updateCheck{}
		loadUpdateCheck()
		if ownCheck.Found != want || !ownCheck.At.Equal(at) {
			t.Errorf("found %q: %+v", found, ownCheck)
		}
	}
	if told != 3 {
		t.Errorf("drew again %d times", told)
	}
}
