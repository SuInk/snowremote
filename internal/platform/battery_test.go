package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParsePmsetBattery(t *testing.T) {
	for _, c := range []struct {
		name, out string
		want      Battery
		ok, low   bool
	}{
		{"on battery, low", "Now drawing from 'Battery Power'\n -InternalBattery-0 (id=4653155)\t19%; discharging; 1:02 remaining present: true\n", Battery{19, true}, true, true},
		{"on battery, exactly 20", "Now drawing from 'Battery Power'\n -InternalBattery-0 (id=4653155)\t20%; discharging; (no estimate) present: true\n", Battery{20, true}, true, false},
		{"low but plugged in", "Now drawing from 'AC Power'\n -InternalBattery-0 (id=4653155)\t7%; charging; 1:40 remaining present: true\n", Battery{7, false}, true, false},
		{"no battery", "Now drawing from 'AC Power'\n", Battery{}, false, false},
		{"UPS only", "Now drawing from 'UPS Power'\n -UPS CP1500 (id=1)\t10%; discharging; 0:09 remaining present: true\n", Battery{}, false, false},
	} {
		got, ok := parsePmsetBattery(c.out)
		if got != c.want || ok != c.ok || got.Below(20) != c.low {
			t.Errorf("%s: got %+v, %v, low %v", c.name, got, ok, got.Below(20))
		}
	}
}

func TestReadSysBattery(t *testing.T) {
	dir := t.TempDir()
	supply := func(name string, files map[string]string) {
		d := filepath.Join(dir, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		for f, v := range files {
			if err := os.WriteFile(filepath.Join(d, f), []byte(v+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	supply("AC", map[string]string{"type": "Mains", "online": "0"})
	supply("hidpp_battery_0", map[string]string{"type": "Battery", "scope": "Device", "capacity": "5", "status": "Discharging"})
	if b, ok := readSysBattery(dir); ok {
		t.Fatalf("a mouse's battery counted: %+v", b)
	}
	supply("BAT0", map[string]string{"type": "Battery", "capacity": "10", "status": "Discharging"})
	supply("BAT1", map[string]string{"type": "Battery", "capacity": "20", "status": "Unknown"})
	if b, ok := readSysBattery(dir); !ok || b != (Battery{15, true}) || !b.Below(20) {
		t.Fatalf("got %+v, %v", b, ok)
	}
	supply("BAT0", map[string]string{"status": "Charging"})
	if b, ok := readSysBattery(dir); !ok || b.Below(20) {
		t.Fatalf("plugged in: %+v, %v", b, ok)
	}
}
