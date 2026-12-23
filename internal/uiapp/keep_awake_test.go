package uiapp

import (
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/platform"
)

// 保持唤醒 holds on battery, lets go below 20%, and holds again once plugged in; off stays off.
func TestKeepAwakeLowBattery(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("caffeinate is the Mac's")
	}
	var battery atomic.Value
	battery.Store(platform.Battery{Percent: 60, OnBattery: true})
	oldRead, oldEvery := readBattery, batteryEvery
	stop, stopped := make(chan struct{}), make(chan struct{})
	readBattery = func() (platform.Battery, bool) {
		select {
		case <-stop: // the watcher runs as long as the app: end it with the test
			close(stopped)
			runtime.Goexit()
		default:
		}
		return battery.Load().(platform.Battery), true
	}
	batteryEvery = 10 * time.Millisecond

	a := &App{pendingUI: make(chan func(), 256)}
	defer func() {
		close(stop)
		<-stopped
		readBattery, batteryEvery = oldRead, oldEvery
		a.settings.KeepAwakeOff = true
		a.applyKeepAwake()
	}()

	settle := func(b platform.Battery) {
		t.Helper()
		battery.Store(b)
		for end := time.Now().Add(200 * time.Millisecond); time.Now().Before(end); {
			select {
			case fn := <-a.pendingUI:
				fn()
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	a.applyKeepAwake()
	for _, c := range []struct {
		b     platform.Battery
		awake bool
	}{
		{platform.Battery{Percent: 60, OnBattery: true}, true},
		{platform.Battery{Percent: 20, OnBattery: true}, true},
		{platform.Battery{Percent: 19, OnBattery: true}, false},
		{platform.Battery{Percent: 19}, true}, // plugged in
	} {
		settle(c.b)
		if got := a.awakeCmd != nil; got != c.awake {
			t.Fatalf("%+v: awake %v, want %v", c.b, got, c.awake)
		}
		if !c.awake {
			continue
		}
		// What macOS itself says: the kind of assertion that holds on battery too.
		out, err := exec.Command("/usr/bin/pmset", "-g", "assertions").Output()
		if err != nil {
			t.Fatal(err)
		}
		held := false
		for _, line := range strings.Split(string(out), "\n") {
			held = held || strings.Contains(line, "pid "+strconv.Itoa(a.awakeCmd.Process.Pid)+"(") && strings.Contains(line, "PreventUserIdleSystemSleep")
		}
		if !held {
			t.Fatalf("%+v: macOS lists no idle sleep assertion:\n%s", c.b, out)
		}
	}

	a.settings.KeepAwakeOff = true
	a.applyKeepAwake()
	settle(platform.Battery{Percent: 19, OnBattery: true})
	settle(platform.Battery{Percent: 90})
	if a.awakeCmd != nil {
		t.Fatal("switched off, but kept awake after charging")
	}
}
