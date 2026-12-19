package platform

// Platform-independent parts of the Windows host (provider_windows.go): key names to virtual-key
// codes and the modifiers to hold. They build everywhere so their tests run on any machine.

import "strings"

// Windows virtual-key codes the host presses.
const (
	vkBack    = 0x08
	vkTab     = 0x09
	vkReturn  = 0x0D
	vkShift   = 0x10
	vkControl = 0x11
	vkMenu    = 0x12 // Alt
	vkEscape  = 0x1B
	vkSpace   = 0x20
	vkPrior   = 0x21
	vkNext    = 0x22
	vkEnd     = 0x23
	vkHome    = 0x24
	vkLeft    = 0x25
	vkUp      = 0x26
	vkRight   = 0x27
	vkDown    = 0x28
	vkDelete  = 0x2E
	vkLWin    = 0x5B
	vkF1      = 0x70
)

// winOEMKeys are the US-layout punctuation keys.
var winOEMKeys = map[rune]uint16{
	';': 0xBA, '=': 0xBB, ',': 0xBC, '-': 0xBD, '.': 0xBE, '/': 0xBF, '`': 0xC0,
	'[': 0xDB, '\\': 0xDC, ']': 0xDD, '\'': 0xDE,
}

// winVKForName is the virtual key for a key name (as x11KeysymForName takes them, or a Mac key code
// turned into a name with macKeyNames).
func winVKForName(name string) (uint16, bool) {
	n := strings.ToLower(name)
	switch n {
	case "return", "enter":
		return vkReturn, true
	case "tab":
		return vkTab, true
	case "space", " ":
		return vkSpace, true
	case "backspace":
		return vkBack, true
	case "delete", "forwarddelete":
		return vkDelete, true
	case "escape", "esc":
		return vkEscape, true
	case "home":
		return vkHome, true
	case "end":
		return vkEnd, true
	case "pageup":
		return vkPrior, true
	case "pagedown":
		return vkNext, true
	case "left", "arrowleft":
		return vkLeft, true
	case "right", "arrowright":
		return vkRight, true
	case "up", "arrowup":
		return vkUp, true
	case "down", "arrowdown":
		return vkDown, true
	case "equal":
		return winOEMKeys['='], true
	case "minus":
		return winOEMKeys['-'], true
	case "bracketleft":
		return winOEMKeys['['], true
	case "bracketright":
		return winOEMKeys[']'], true
	case "quote":
		return winOEMKeys['\''], true
	case "semicolon":
		return winOEMKeys[';'], true
	case "comma":
		return winOEMKeys[','], true
	case "period":
		return winOEMKeys['.'], true
	case "slash":
		return winOEMKeys['/'], true
	case "backslash":
		return winOEMKeys['\\'], true
	case "grave", "backquote":
		return winOEMKeys['`'], true
	}
	if len(n) >= 2 && n[0] == 'f' {
		k := 0
		for _, c := range n[1:] {
			if c < '0' || c > '9' {
				k = -1
				break
			}
			k = k*10 + int(c-'0')
		}
		if k >= 1 && k <= 24 {
			return uint16(vkF1 + k - 1), true
		}
	}
	rs := []rune(n)
	if len(rs) == 1 {
		r := rs[0]
		switch {
		case r >= 'a' && r <= 'z':
			return uint16(r - 'a' + 'A'), true
		case r >= '0' && r <= '9':
			return uint16(r), true
		}
		if vk, ok := winOEMKeys[r]; ok {
			return vk, true
		}
	}
	return 0, false
}

// winModifierVKs are the modifier keys to hold for the clients' modifier names. As on Linux, the
// clients speak the Mac's shortcuts, so "cmd" is Ctrl here; "win"/"super"/"meta" is the Windows key.
func winModifierVKs(mods []string) []uint16 {
	var out []uint16
	add := func(vk uint16) {
		for _, k := range out {
			if k == vk {
				return
			}
		}
		out = append(out, vk)
	}
	for _, m := range mods {
		switch strings.ToLower(m) {
		case "cmd", "command", "ctrl", "control":
			add(vkControl)
		case "super", "meta", "win":
			add(vkLWin)
		case "alt", "option", "opt":
			add(vkMenu)
		case "shift":
			add(vkShift)
		}
	}
	return out
}
