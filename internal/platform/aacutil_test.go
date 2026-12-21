package platform

import "testing"

func TestAACSpecificConfigAndStripADTS(t *testing.T) {
	asc := aacSpecificConfig(48000, 2)
	if len(asc) != 2 || asc[0] != 0x11 || asc[1] != 0x90 {
		t.Fatalf("expected 48kHz stereo ASC [0x11 0x90], got [%#x %#x]", asc[0], asc[1])
	}
	asc44 := aacSpecificConfig(44100, 1)
	if len(asc44) != 2 || asc44[0] != 0x12 || asc44[1] != 0x08 {
		t.Fatalf("expected 44.1kHz mono ASC [0x12 0x08], got [%#x %#x]", asc44[0], asc44[1])
	}

	raw := []byte{0x21, 0x10, 0x04, 0x60, 0x8c, 0x1c}
	adtsNoCRC := append([]byte{0xff, 0xf1, 0x4c, 0x80, 0x01, 0xbf, 0xfc}, raw...)
	if got := stripADTSHeader(adtsNoCRC); len(got) != len(raw) || got[0] != 0x21 {
		t.Fatalf("stripADTSHeader(no CRC) = %x, want %x", got, raw)
	}
	if got := stripADTSHeader(raw); len(got) != len(raw) {
		t.Fatalf("stripADTSHeader(raw) mutated raw packet: %x", got)
	}
}
