package host

import (
	"sync"
	"time"

	"anyremote/internal/protocol"
)

// typedAhead is how many keys and pieces of text are kept while one before them is missing.
const typedAhead = 2000

// typing is what devices typed here, by device and typist (protocol.InputEvent.Seq): it outlasts their
// connections, as what isn't answered for is sent again over the next.
type typing struct {
	mu sync.Mutex
	by map[string]*typistHere
}

type typistHere struct {
	mu    sync.Mutex
	done  uint64                         // all up to here were typed
	ahead map[uint64]protocol.InputEvent // came before one that is missing
	at    time.Time                      // under typing.mu
}

func (t *typing) of(key string) *typistHere {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	h := t.by[key]
	if h == nil {
		for k, v := range t.by {
			if now.Sub(v.at) > time.Hour {
				delete(t.by, k)
			}
		}
		if t.by == nil {
			t.by = map[string]*typistHere{}
		}
		h = &typistHere{ahead: map[uint64]protocol.InputEvent{}}
		t.by[key] = h
	}
	h.at = now
	return h
}

// take has put called for an event and those that waited for it, once each and in order. It returns
// up to where everything was typed.
func (h *typistHere) take(ev protocol.InputEvent, put func(protocol.InputEvent)) uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ev.Seq > h.done && len(h.ahead) < typedAhead {
		h.ahead[ev.Seq] = ev
	}
	for {
		if next, ok := h.ahead[h.done+1]; ok {
			h.done++
			delete(h.ahead, h.done)
			put(next)
		} else if h.done+1 < ev.From {
			h.done++ // the device gave up on it, or typed it before this app started
			if len(h.ahead) == 0 {
				h.done = ev.From - 1
			}
		} else {
			return h.done
		}
	}
}

func (c *clientConn) typeInput(ev protocol.InputEvent) {
	h := c.srv.typing.of(c.deviceID + "/" + ev.Typist)
	done := h.take(ev, func(ev protocol.InputEvent) { _ = c.srv.plat.InjectInput(ev) })
	out, _ := protocol.NewEnvelope(protocol.MsgInputAck, "", protocol.InputAck{Typist: ev.Typist, Seq: done})
	_ = c.sendEnvelope(out)
}
