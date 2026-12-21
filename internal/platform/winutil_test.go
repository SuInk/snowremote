package platform

import "testing"

func TestWinVKForName(t *testing.T) {
	cases := map[string]uint16{"enter": vkReturn, "a": 'A', "Z": 'Z', "7": '7', "f5": vkF1 + 4, "pagedown": vkNext, ";": 0xBA, "slash": 0xBF}
	for name, want := range cases {
		if got, ok := winVKForName(name); !ok || got != want {
			t.Errorf("%q = %#x %v, want %#x", name, got, ok, want)
		}
	}
	if _, ok := winVKForName("nope"); ok {
		t.Error("unknown key accepted")
	}
	mods := winModifierVKs([]string{"cmd", "ctrl", "shift", "win", "option"})
	if len(mods) != 4 || mods[0] != vkControl || mods[1] != vkShift || mods[2] != vkLWin || mods[3] != vkMenu {
		t.Errorf("mods = %v", mods)
	}
}

func TestEncodeWinDropFilesAndIconPNG(t *testing.T) {
	raw := encodeWinDropFiles([]string{`C:\Users\plan\a.txt`, `D:\b.png`})
	if len(raw) <= 24 || raw[0] != 20 || raw[16] != 1 {
		t.Fatalf("unexpected DROPFILES header: %v", raw[:min(20, len(raw))])
	}
	if raw[len(raw)-1] != 0 || raw[len(raw)-2] != 0 || raw[len(raw)-3] != 0 || raw[len(raw)-4] != 0 {
		t.Fatalf("expected UTF-16 double-NUL suffix, got %v", raw[len(raw)-4:])
	}

	pix := make([]byte, 4*4*4)
	pix[0], pix[1], pix[2], pix[3] = 255, 128, 64, 255
	pngBytes, err := bgraIconToPNG(pix, 4)
	if err != nil || len(pngBytes) < 16 || string(pngBytes[1:4]) != "PNG" {
		t.Fatalf("bgraIconToPNG failed: len=%d err=%v", len(pngBytes), err)
	}
}
