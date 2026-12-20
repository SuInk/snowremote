package host

import (
	"testing"
	"time"
)

// A LAN carrying JPEG pictures of 230 KB, two of them waiting: no step down from 2880 px.
func TestABRJudgesBigFramesInFrames(t *testing.T) {
	a := newAdaptiveController(true)
	for i := 0; i < 20; i++ {
		a.NoteFrame(230 * 1024)
		if _, changed := a.ObserveAck(8, 460*1024, 1, false); changed && a.tier < abrStartTier {
			t.Fatalf("stepped down to tier %d on a LAN", a.tier)
		}
	}
	// Video frames of 20 KB with as much waiting is congestion.
	b := newAdaptiveController(true)
	b.lastTierChange = b.lastTierChange.Add(-time.Second)
	b.NoteFrame(20 * 1024)
	if _, changed := b.ObserveAck(8, 460*1024, 1, false); !changed || b.tier >= abrStartTier {
		t.Fatalf("tier %d: small frames with 460 KB waiting should step down", b.tier)
	}
}
