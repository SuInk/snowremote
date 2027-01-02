package host

import (
	"sync"

	"anyremote/internal/protocol"
)

// One pending sample per connection. Never hold the video queue open for
// telemetry. A dropped picture simply won't match at the receiver.
type inputFeedback struct {
	mu      sync.Mutex
	pending protocol.InputFrame
	after   uint64
	ready   []protocol.InputFrame
}

func (f *inputFeedback) input(ev protocol.InputEvent, now uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pending = protocol.InputFrame{Probe: ev.Probe, WindowID: ev.WindowID}
	f.after = now
}

func (f *inputFeedback) picture(capture uint64, vf protocol.VideoFrame) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pending.Probe == 0 || f.pending.WindowID != vf.WindowID || capture < f.after {
		return
	}
	if capture-f.after <= 2_000_000 && len(f.ready) < 8 {
		f.pending.SentUs = vf.TimestampUs
		f.ready = append(f.ready, f.pending)
	}
	f.pending = protocol.InputFrame{}
}

func (f *inputFeedback) take() []protocol.InputFrame {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.ready
	f.ready = nil
	return out
}
