package host

import (
	"testing"
	"time"
)

// A LAN carrying JPEG pictures of 230 KB, two of them waiting: no step down from 2880 px.
func TestABRJudgesBigFramesInFrames(t *testing.T) {
	a := newAdaptiveController(true)
	now := time.Now()
	for i := 0; i < 120; i++ {
		now = now.Add(16 * time.Millisecond)
		a.NoteFrame(230 * 1024)
		a.observe(now, 8, 460*1024, 1, false)
		if a.tier < abrStartTier {
			t.Fatalf("stepped down to tier %d on a LAN", a.tier)
		}
	}
	// Video frames of 20 KB with as much waiting is congestion.
	b := newAdaptiveController(true)
	now = time.Now()
	for i := 0; i < 120; i++ {
		now = now.Add(16 * time.Millisecond)
		b.NoteFrame(20 * 1024)
		b.observe(now, 8, 460*1024, 1, false)
	}
	if b.tier >= abrStartTier {
		t.Fatalf("tier %d: small frames with 460 KB waiting should step down", b.tier)
	}
}
