package host

import (
	"math/rand"
	"testing"
	"time"

	"anyremote/internal/transport"
)

func TestWayPicker(t *testing.T) {
	ms := func(n int) transport.Look { return transport.Look{N: 30, RTT: time.Duration(n) * time.Millisecond} }
	dead := transport.Look{N: 20, Lost: 3, Missed: 7, RTT: 20 * time.Millisecond}
	lossy := transport.Look{N: 22, Lost: 9, RTT: 40 * time.Millisecond}
	old := transport.Look{Lost: 28, Missed: 32}
	type phase struct {
		secs          int
		direct, other transport.Look
	}
	for name, c := range map[string]struct {
		phases []phase
		moves  int
		other  bool
		within time.Duration // of the last phase's beginning
	}{
		"direct is quicker":                  {[]phase{{60, ms(20), ms(60)}}, 0, false, 0},
		"both the same":                      {[]phase{{60, ms(40), ms(40)}}, 0, false, 0},
		"a little quicker":                   {[]phase{{60, ms(60), ms(48)}}, 0, false, 0},
		"much quicker, but both quick":       {[]phase{{60, ms(16), ms(4)}}, 0, false, 0},
		"quicker":                            {[]phase{{60, ms(120), ms(40)}}, 1, true, 4 * time.Second},
		"direct loses much":                  {[]phase{{60, lossy, ms(60)}}, 1, true, 4 * time.Second},
		"only for a moment":                  {[]phase{{10, ms(20), ms(40)}, {2, ms(200), ms(40)}, {20, ms(20), ms(40)}}, 0, false, 0},
		"there and back":                     {[]phase{{20, ms(120), ms(40)}, {30, ms(20), ms(60)}}, 2, false, 4 * time.Second},
		"direct dies":                        {[]phase{{10, ms(20), ms(60)}, {10, dead, ms(60)}}, 1, true, time.Second},
		"dies soon after a move":             {[]phase{{5, ms(120), ms(40)}, {10, ms(120), dead}}, 2, false, time.Second},
		"both die":                           {[]phase{{10, ms(20), ms(60)}, {10, dead, dead}}, 0, false, 0},
		"the phone is older":                 {[]phase{{60, old, old}}, 0, false, 0},
		"nothing from the other":             {[]phase{{60, ms(200), old}}, 0, false, 0},
		"quicker, but it loses as much more": {[]phase{{60, ms(90), transport.Look{N: 20, Lost: 11, RTT: 40 * time.Millisecond}}}, 0, false, 0},
	} {
		var w wayPicker
		now := time.Unix(1000, 0)
		moves, last, began := 0, time.Time{}, now
		for _, p := range c.phases {
			began = now
			for range p.secs * 4 {
				if w.compare(now, [2]any{1, 2}, p.direct, p.other, false) {
					moves, last = moves+1, now
				}
				now = now.Add(transport.AskEvery)
			}
		}
		if moves != c.moves || w.second() != c.other || moves > 0 && last.Sub(began) > c.within {
			t.Errorf("%s: %d moves, the other %v, the last after %v", name, moves, w.second(), last.Sub(began))
		}
	}

	// Two ways that keep changing places: ever fewer moves, not one each time.
	var w wayPicker
	now, moves := time.Unix(1000, 0), 0
	for i := range 4 * 600 {
		a, b := ms(120), ms(40)
		if i/40%2 == 1 {
			a, b = b, a
		}
		if w.compare(now, [2]any{1, 2}, a, b, false) {
			moves++
		}
		now = now.Add(transport.AskEvery)
	}
	if moves > 9 {
		t.Errorf("%d moves in ten minutes", moves)
	}
	// Another connection begins with the direct way.
	w.compare(now, [2]any{3, 2}, ms(20), ms(20), false)
	if w.second() {
		t.Error("a new direct way isn't tried")
	}
	// Two alike and restless: chance alone moves nothing.
	w, moves = wayPicker{}, 0
	r := rand.New(rand.NewSource(1))
	for range 4 * 600 {
		if w.compare(now, [2]any{1, 2}, ms(30+r.Intn(60)), ms(30+r.Intn(60)), false) {
			moves++
		}
		now = now.Add(transport.AskEvery)
	}
	if moves > 0 {
		t.Errorf("%d moves between equals", moves)
	}
}

func TestTailnetStandby(t *testing.T) {
	var w wayPicker
	now := time.Unix(1000, 0)
	direct := transport.Look{N: 30, RTT: 120 * time.Millisecond}
	tunnel := transport.Look{N: 30, RTT: 10 * time.Millisecond}
	check := func(d transport.Look) bool {
		now = now.Add(transport.AskEvery)
		return w.compare(now, [2]any{1, 2}, d, tunnel, true)
	}
	for range 100 {
		if check(direct) {
			t.Fatal("faster tunnel displaced healthy P2P")
		}
	}
	stalled := direct
	stalled.Missed = waySilent
	if !check(stalled) || !w.second() {
		t.Fatal("stalled P2P did not fall back")
	}
	for range int(wayHold/transport.AskEvery) - 1 {
		if check(direct) {
			t.Fatal("resumed before cooldown")
		}
	}
	if !check(direct) || w.second() {
		t.Fatal("stayed on the tunnel after P2P recovered")
	}
}
