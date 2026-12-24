package uiapp

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakePmset stands in for pmset and sudo, so that no test touches this Mac's own sleep. It returns
// the file that holds disablesleep.
func fakePmset(t *testing.T, dir string) string {
	t.Helper()
	state := filepath.Join(dir, "state")
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	oldS, oldP, oldE := sudoPath, pmsetPath, lidEvery
	t.Cleanup(func() { sudoPath, pmsetPath, lidEvery = oldS, oldP, oldE })
	pmsetPath = write("pmset", `if [ "$1" = -g ]; then echo " SleepDisabled		$(cat '`+state+`' 2>/dev/null || echo 0)"; else [ "$1 $2" = "-a disablesleep" ] && echo "$3" > '`+state+`'; fi`)
	sudoPath = write("sudo", `[ "$1" = -n ] || exit 1; shift; [ "$1" = -l ] && exit 0; exec "$@"`)
	lidEvery = 50 * time.Millisecond
	return state
}

func waitState(t *testing.T, what, state, want string) {
	t.Helper()
	var b []byte
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if b, _ = os.ReadFile(state); strings.TrimSpace(string(b)) == want {
			return
		}
	}
	t.Fatalf("%s: disablesleep is %q, want %q", what, b, want)
}

func TestLidKeeper(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a MacBook's")
	}
	dir := t.TempDir()
	state := fakePmset(t, dir)
	k := newLidKeeper(dir, func(err error) {
		if err != nil {
			t.Error(err)
		}
	})
	defer func() { close(k.want); <-k.done; k.endGuard() }()

	k.want <- true
	waitState(t, "on", state, "1")
	_ = os.WriteFile(state, []byte("0"), 0o644)
	waitState(t, "cleared by macOS", state, "1")
	k.want <- false
	waitState(t, "off", state, "0")
	for end := time.Now().Add(5 * time.Second); k.ours(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still marked as ours")
		}
	}

	// SleepCat has it on already: it stays on when we let go.
	_ = os.WriteFile(state, []byte("1"), 0o644)
	k.want <- true
	k.want <- false
	time.Sleep(200 * time.Millisecond)
	waitState(t, "someone else's", state, "1")

	// Left on by a crash of the Mac: turned off at the next launch.
	_ = os.WriteFile(k.mark, nil, 0o600)
	k.want <- false
	waitState(t, "left by a crash", state, "0")
}

// Killed outright, the app still leaves the Mac able to sleep.
func TestLidKeeperKilled(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a MacBook's")
	}
	if dir := os.Getenv("ANYREMOTE_LID_CHILD"); dir != "" {
		fakePmset(t, dir)
		newLidKeeper(dir, func(error) {}).want <- true
		time.Sleep(time.Minute)
		return
	}
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	cmd := exec.Command(os.Args[0], "-test.run", "^TestLidKeeperKilled$")
	cmd.Env = append(os.Environ(), "ANYREMOTE_LID_CHILD="+dir)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	waitState(t, "on", state, "1")
	_ = cmd.Process.Kill()
	waitState(t, "killed", state, "0")
}

func TestLidRule(t *testing.T) {
	if parseSleepDisabled("System-wide power settings:\n SleepDisabled\t\t0\n sleep 1\n") || !parseSleepDisabled(" SleepDisabled\t\t1\n") {
		t.Fatal("SleepDisabled misread")
	}
	if runtime.GOOS != "darwin" {
		return
	}
	f := filepath.Join(t.TempDir(), "rule")
	if err := os.WriteFile(f, []byte(lidRule(501)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/sbin/visudo", "-c", "-f", f).CombinedOutput(); err != nil {
		t.Fatalf("visudo: %v %s", err, out)
	}
	if out, err := exec.Command("/bin/sh", "-n", "-c", lidRuleScript(501)).CombinedOutput(); err != nil {
		t.Fatalf("script: %v %s", err, out)
	}
}

// The switch is there on a laptop only; a low battery and turning off control let the lid sleep.
func TestLidSwitch(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a MacBook's")
	}
	state := fakePmset(t, t.TempDir())
	a, _, tt := macApp(t)
	a.batteryWatched = true // this test says what the battery is
	a.page, a.prefsSub = navPreferences, "host"
	if !pump(t, tt, time.Second, func() bool { return tt.HasText("保持唤醒") }) || tt.HasText("合盖也保持唤醒") {
		t.Fatalf("without a battery: %v", tt.Texts())
	}
	a.hasBattery = true
	a.toggleFold("open:prefs-advanced")
	if !pump(t, tt, time.Second, func() bool { return tt.HasText("合盖也保持唤醒") }) {
		t.Fatalf("on a laptop: %v", tt.Texts())
	}
	a.setLidAwake(true)
	defer func() {
		a.settings.KeepAwakeOff = true
		a.applyKeepAwake()
		waitState(t, "end", state, "0")
		for sent := 0; sent != a.lidSeq; time.Sleep(time.Millisecond) { // until the last wish is in
			a.lidMu.Lock()
			sent = a.lidSent
			a.lidMu.Unlock()
		}
		close(a.lid.want)
		<-a.lid.done
	}()
	if !pump(t, tt, 3*time.Second, func() bool { return a.settings.LidAwake }) {
		t.Fatalf("not on: %q", a.lidErr)
	}
	waitState(t, "on", state, "1")
	snap(t, tt, "lid_awake.png")
	a.batteryLow = true
	a.applyKeepAwake()
	waitState(t, "low battery", state, "0")
	a.batteryLow = false
	a.applyKeepAwake()
	waitState(t, "plugged in", state, "1")
	a.settings.HostOff = true
	a.applyKeepAwake()
	waitState(t, "control off", state, "0")
}
