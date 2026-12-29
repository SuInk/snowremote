package uiapp

import "testing"

func TestActivityPreference(t *testing.T) {
	dir := t.TempDir()
	app := &App{configDir: dir}
	app.loadActivityPreference()
	if app.activityOff {
		t.Fatal("unexpected initial opt-out")
	}
	app.setActivityEnabled(false)
	// A viewer can save an older copy of UI preferences before quitting.
	saveUserSettings(dir, defaultUserSettings())
	reopened := &App{configDir: dir}
	reopened.loadActivityPreference()
	if !reopened.activityOff {
		t.Fatal("lost opt-out")
	}
	reopened.setActivityEnabled(true)
	app.loadActivityPreference()
	if app.activityOff {
		t.Fatal("could not turn reporting back on")
	}
}
