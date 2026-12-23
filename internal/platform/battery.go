package platform

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Battery is a laptop's battery: how full it is, and whether the computer runs on it now.
type Battery struct {
	Percent   int
	OnBattery bool // not plugged in
}

// Below says whether the computer runs on a battery with less than percent left. Plugged in, it
// never does, however empty the battery.
func (b Battery) Below(percent int) bool { return b.OnBattery && b.Percent < percent }

// parsePmsetBattery reads `pmset -g batt`; false when the Mac has no built-in battery. A UPS is
// listed there too, and is not one.
func parsePmsetBattery(out string) (Battery, bool) {
	b := Battery{OnBattery: strings.Contains(out, "'Battery Power'")}
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "InternalBattery") {
			continue
		}
		before, _, ok := strings.Cut(line, "%")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(before[strings.LastIndexAny(before, " \t")+1:])
		if err != nil {
			continue
		}
		b.Percent = n
		return b, true
	}
	return Battery{}, false
}

// readSysBattery reads Linux's /sys/class/power_supply (dir). Several batteries count as their
// average, and one discharging means the computer isn't plugged in. Those of a mouse or a headset
// (scope Device) are left out.
func readSysBattery(dir string) (Battery, bool) {
	names, _ := filepath.Glob(filepath.Join(dir, "*"))
	var b Battery
	sum, count := 0, 0
	for _, d := range names {
		read := func(name string) string {
			v, _ := os.ReadFile(filepath.Join(d, name))
			return strings.TrimSpace(string(v))
		}
		if read("type") != "Battery" || read("scope") == "Device" {
			continue
		}
		n, err := strconv.Atoi(read("capacity"))
		if err != nil {
			continue
		}
		sum += n
		count++
		if read("status") == "Discharging" {
			b.OnBattery = true
		}
	}
	if count == 0 {
		return Battery{}, false
	}
	b.Percent = sum / count
	return b, true
}
