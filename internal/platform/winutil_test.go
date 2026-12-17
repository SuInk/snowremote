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
