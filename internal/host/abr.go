package host

import (
	"slices"
	"sync"
	"time"

	"anyremote/internal/platform"
)

// abrTier defines capture parameters from Tier 0 (Extreme Weak Net <150Kbps) up to Tier 3 (LAN/5G HD).
type abrTier struct {
	MaxFPS   int
	MaxWidth int
	Quality  int
}

// The stream is captured at the Mac's 2x pixel density, so a 1600-point window is 3200 pixels wide:
// the top tier sends it at full Retina resolution, and lower tiers trade sharpness for bandwidth.
var abrLadder = []abrTier{
	{MaxFPS: 12, MaxWidth: 960, Quality: 40},  // Tier 0: severe congestion, pictures queue >320ms
	{MaxFPS: 20, MaxWidth: 1440, Quality: 58}, // Tier 1: 150..320ms of queue
	{MaxFPS: 30, MaxWidth: 2048, Quality: 74}, // Tier 2: 70..150ms of queue
	{MaxFPS: 60, MaxWidth: 2880, Quality: 84}, // Tier 3: 30..70ms of queue
	{MaxFPS: 60, MaxWidth: 5120, Quality: 94}, // Tier 4: clear link (<30ms of queue), full Retina up to 5K
}

const (
	// abrBaseWindow is how long the quickest delivery seen counts as the network's own delay: two
	// windows are kept, so a longer way (Wi-Fi to cellular) is taken for one within a minute.
	abrBaseWindow = 30 * time.Second
	// abrMaxBase is the most delay put down to distance: a stream that is slow from its first
	// picture is congested, not far away.
	abrMaxBase = 200.0
	// After a step up that didn't hold, the next one waits longer, up to abrMaxUpWait.
	abrUpWait    = 2 * time.Second
	abrMaxUpWait = 30 * time.Second
	// abrWindow is what a step down is judged by. A cellular network stalls for half a second now
	// and then with bandwidth to spare: most of the window's pictures are still quick then, while
	// on a full network none are.
	abrWindow     = 1200 * time.Millisecond
	abrMinSpan    = 800 * time.Millisecond // less than this says nothing yet
	abrMinSamples = 5
	abrDownWait   = time.Second // between two steps down, for the last one to show
)

// abrStartTier is where a stream begins: sharp, since congestion drops it within a second.
const abrStartTier = 3

// adaptiveController adjusts capture resolution, FPS, and JPEG quality smoothly based on
// live end-to-end FrameAck delivery latency and SCTP queue backpressure.
type adaptiveController struct {
	mu             sync.Mutex
	enabled        bool
	lockRes        bool // keep lockedWidth and lockedQuality fixed; reduce only MaxFPS under congestion
	lockedWidth    int
	lockedQuality  int
	tier           int
	smoothedRTTMs  float64
	base           baseDelay
	lastTierChange time.Time
	lastUp         time.Time     // the last step up
	upWait         time.Duration // how long to wait before the next one
	recent         ackWindow     // since the last step
	goodStreak     int
	maxWidthCap    int     // the viewer shows the picture this many pixels wide at most: no point sending more
	maxQualityCap  int     // optional ceiling for lower-bitrate presets (e.g. Smooth)
	frameBytes     float64 // a frame's usual size: what is waiting to go is judged in frames, not bytes
}

// abrSample is one acknowledged picture: how long it took, and what was waiting to go then.
type abrSample struct {
	at              time.Time
	deliveryMs, buf float64
}

// ackWindow is the pictures acknowledged lately.
type ackWindow []abrSample

// usual adds a sample and returns the delivery time and backlog that a quarter of the recent
// pictures stayed under; ok is false with too little to judge by.
func (w *ackWindow) usual(s abrSample) (deliveryMs, buf float64, ok bool) {
	recent := append(*w, s)
	old := 0
	for len(recent)-old > abrMinSamples && s.at.Sub(recent[old].at) > abrWindow {
		old++
	}
	for s.at.Sub(recent[old].at) > 4*abrWindow {
		old++ // a still picture sends few: these are from before it
	}
	recent = slices.Delete(recent, 0, old)
	*w = recent
	n := len(recent)
	if n < abrMinSamples || s.at.Sub(recent[0].at) < abrMinSpan {
		return 0, 0, false
	}
	ms, bufs := make([]float64, n), make([]float64, n)
	for i, r := range recent {
		ms[i], bufs[i] = r.deliveryMs, r.buf
	}
	slices.Sort(ms)
	slices.Sort(bufs)
	return ms[n/4], bufs[n/4], true
}

// NoteFrame tells the controller how big a frame that went out was. JPEG pictures (the Mac and
// Windows clients) run to a few hundred KB each where video frames are tens: a fixed byte limit on
// what is still waiting would call one picture congestion and drop a LAN to 1440 px.
func (a *adaptiveController) NoteFrame(n int) {
	a.mu.Lock()
	if a.frameBytes == 0 {
		a.frameBytes = float64(n)
	} else {
		a.frameBytes = 0.9*a.frameBytes + 0.1*float64(n)
	}
	a.mu.Unlock()
}

// SetMaxWidthCap limits every tier's width to what the viewer can show (0: no limit).
func (a *adaptiveController) SetMaxWidthCap(w int) {
	a.mu.Lock()
	a.maxWidthCap = w
	a.mu.Unlock()
}

// Configure updates adaptive mode, locked-resolution mode (drop FPS first instead of downscaling),
// and width/quality ceilings from a client's stream request.
func (a *adaptiveController) Configure(adaptive, lockRes bool, maxWidth, quality int) {
	a.mu.Lock()
	a.enabled = adaptive
	a.lockRes = !adaptive && lockRes
	a.maxWidthCap = maxWidth
	if adaptive && quality > 0 && quality < 84 {
		a.maxQualityCap = quality
	} else {
		a.maxQualityCap = 0
	}
	if a.lockRes {
		a.lockedWidth = maxWidth
		a.lockedQuality = quality
	}
	a.mu.Unlock()
}

func (a *adaptiveController) Active() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.enabled || a.lockRes
}

func (a *adaptiveController) width(t abrTier) int {
	if a.lockRes {
		return a.lockedWidth
	}
	if a.maxWidthCap > 0 && a.maxWidthCap < t.MaxWidth {
		return a.maxWidthCap
	}
	return t.MaxWidth
}

func (a *adaptiveController) quality(t abrTier) int {
	if a.lockRes {
		return a.lockedQuality
	}
	if a.maxQualityCap > 0 && a.maxQualityCap < t.Quality {
		return a.maxQualityCap
	}
	return t.Quality
}

func newAdaptiveController(enabled bool) *adaptiveController {
	return &adaptiveController{
		enabled:        enabled,
		tier:           abrStartTier,
		lastTierChange: time.Now(),
		upWait:         abrUpWait,
	}
}

// baseDelay is the network's own delay, as far as the pictures' deliveries tell.
type baseDelay struct {
	baseMs     float64 // the quickest delivery in this window: the way there and back, without a queue
	prevBaseMs float64 // and in the window before
	baseSince  time.Time
}

// queueMs is how much of the delivery time is waiting in a queue: what it takes beyond the
// network's own delay. A computer far away with bandwidth to spare has none, and keeps its 60 fps.
func (a *baseDelay) queueMs(deliveryMs, usualMs float64, now time.Time) float64 {
	if a.baseSince.IsZero() || now.Sub(a.baseSince) > abrBaseWindow {
		a.prevBaseMs, a.baseMs, a.baseSince = a.baseMs, deliveryMs, now
	}
	a.baseMs = min(a.baseMs, deliveryMs)
	base := a.baseMs
	if a.prevBaseMs > 0 {
		base = min(base, a.prevBaseMs)
	}
	return max(0, usualMs-min(base, abrMaxBase))
}

func (a *adaptiveController) SetEnabled(on bool) {
	a.mu.Lock()
	a.enabled = on
	a.mu.Unlock()
}

func (a *adaptiveController) Enabled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.enabled
}

func (a *adaptiveController) CurrentOptions(windowID uint32, showCursor bool) platform.StreamOptions {
	a.mu.Lock()
	t := abrLadder[a.tier]
	opts := platform.StreamOptions{
		WindowID:   windowID,
		MaxFPS:     t.MaxFPS,
		MaxWidth:   a.width(t),
		Quality:    a.quality(t),
		ShowCursor: showCursor,
	}
	a.mu.Unlock()
	return opts
}

// ObserveAck updates EWMA delivery latency and returns (newTierOpts, true) when a tier transition is needed.
func (a *adaptiveController) ObserveAck(deliveryMs float64, sctpBufferedBytes uint64, windowID uint32, showCursor bool) (platform.StreamOptions, bool) {
	return a.observe(time.Now(), deliveryMs, sctpBufferedBytes, windowID, showCursor)
}

func (a *adaptiveController) observe(now time.Time, deliveryMs float64, sctpBufferedBytes uint64, windowID uint32, showCursor bool) (platform.StreamOptions, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.enabled && !a.lockRes {
		return platform.StreamOptions{}, false
	}

	if deliveryMs < 0 {
		deliveryMs = 0
	}
	if a.smoothedRTTMs == 0 {
		a.smoothedRTTMs = deliveryMs
	} else {
		a.smoothedRTTMs = 0.72*a.smoothedRTTMs + 0.28*deliveryMs
	}

	// The byte limits are for frames of up to 32 KB (video); bigger frames scale them, so it takes
	// about the same number of frames waiting to step down.
	scale := 1.0
	if a.frameBytes > 32*1024 {
		scale = a.frameBytes / (32 * 1024)
	}
	usualMs, buf, ok := a.recent.usual(abrSample{now, deliveryMs, float64(sctpBufferedBytes) / scale})
	queue := a.base.queueMs(deliveryMs, usualMs, now)
	if !ok {
		return platform.StreamOptions{}, false
	}
	desired := len(abrLadder) - 1
	switch {
	case queue > 320 || buf > 512*1024:
		desired = 0
	case queue > 150 || buf > 220*1024:
		desired = 1
	case queue > 70 || buf > 128*1024:
		desired = 2
	case queue > 30 || buf > 64*1024:
		desired = 3
	}

	if desired < a.tier {
		// One step at a time: the next only if this one didn't clear the queue.
		a.goodStreak = 0
		if now.Sub(a.lastTierChange) >= abrDownWait {
			if !a.lastUp.IsZero() && now.Sub(a.lastUp) < 10*time.Second {
				a.upWait = min(2*a.upWait, abrMaxUpWait) // more than this network carries: don't keep trying
				a.lastUp = time.Time{}
			} else if a.lastUp.IsZero() {
				// Already penalized this step-up; keep upWait for the recovery step instead of resetting to 2s.
			} else {
				a.upWait = abrUpWait
			}
			a.tier--
			a.lastTierChange = now
			a.recent = a.recent[:0]
			t := abrLadder[a.tier]
			return platform.StreamOptions{
				WindowID:   windowID,
				MaxFPS:     t.MaxFPS,
				MaxWidth:   a.width(t),
				Quality:    a.quality(t),
				ShowCursor: showCursor,
			}, true
		}
		return platform.StreamOptions{}, false
	}

	if desired > a.tier {
		// Step up quickly on ultra-low-latency LAN (<20ms) so Retina Tier 4 engages within ~0.5s,
		// while upgrading cautiously over WAN links to avoid oscillation.
		a.goodStreak++
		needStreak := 12
		cooldown := a.upWait
		if a.smoothedRTTMs < 20 && buf < 32*1024 && a.tier >= abrStartTier {
			needStreak = 4
			cooldown = max(500*time.Millisecond, a.upWait-abrUpWait)
		}
		if a.goodStreak >= needStreak && now.Sub(a.lastTierChange) >= cooldown {
			a.tier++
			a.lastUp = now
			a.goodStreak = 0
			a.lastTierChange = now
			t := abrLadder[a.tier]
			return platform.StreamOptions{
				WindowID:   windowID,
				MaxFPS:     t.MaxFPS,
				MaxWidth:   a.width(t),
				Quality:    a.quality(t),
				ShowCursor: showCursor,
			}, true
		}
	} else {
		a.goodStreak = 0
	}
	return platform.StreamOptions{}, false
}
