package host

import (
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
	{MaxFPS: 12, MaxWidth: 960, Quality: 40},  // Tier 0: severe congestion, >320ms
	{MaxFPS: 20, MaxWidth: 1440, Quality: 58}, // Tier 1: weak 4G or a relay, 150..320ms
	{MaxFPS: 30, MaxWidth: 2048, Quality: 74}, // Tier 2: moderate WAN, 70..150ms
	{MaxFPS: 60, MaxWidth: 2880, Quality: 84}, // Tier 3: good Wi-Fi or 5G, 30..70ms
	{MaxFPS: 60, MaxWidth: 3840, Quality: 90}, // Tier 4: LAN, full Retina, <30ms
}

// abrStartTier is where a stream begins: sharp, since congestion drops it within a second.
const abrStartTier = 3

// adaptiveController adjusts capture resolution, FPS, and JPEG quality smoothly based on
// live end-to-end FrameAck delivery latency and SCTP queue backpressure.
type adaptiveController struct {
	mu             sync.Mutex
	enabled        bool
	tier           int
	smoothedRTTMs  float64
	lastTierChange time.Time
	goodStreak     int
	maxWidthCap    int     // the phone shows the picture this many pixels wide at most: no point sending more
	frameBytes     float64 // a frame's usual size: what is waiting to go is judged in frames, not bytes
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

// SetMaxWidthCap limits every tier's width to what the phone can show (0: no limit).
func (a *adaptiveController) SetMaxWidthCap(w int) {
	a.mu.Lock()
	a.maxWidthCap = w
	a.mu.Unlock()
}

func (a *adaptiveController) width(t abrTier) int {
	if a.maxWidthCap > 0 && a.maxWidthCap < t.MaxWidth {
		return a.maxWidthCap
	}
	return t.MaxWidth
}

func newAdaptiveController(enabled bool) *adaptiveController {
	return &adaptiveController{
		enabled:        enabled,
		tier:           abrStartTier,
		lastTierChange: time.Now(),
	}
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
	a.mu.Unlock()
	return platform.StreamOptions{
		WindowID:   windowID,
		MaxFPS:     t.MaxFPS,
		MaxWidth:   a.width(t),
		Quality:    t.Quality,
		ShowCursor: showCursor,
	}
}

// ObserveAck updates EWMA delivery latency and returns (newTierOpts, true) when a tier transition is needed.
func (a *adaptiveController) ObserveAck(deliveryMs float64, sctpBufferedBytes uint64, windowID uint32, showCursor bool) (platform.StreamOptions, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.enabled {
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
	buf := float64(sctpBufferedBytes) / scale
	desired := len(abrLadder) - 1
	switch {
	case a.smoothedRTTMs > 320 || buf > 512*1024:
		desired = 0
	case a.smoothedRTTMs > 150 || buf > 220*1024:
		desired = 1
	case a.smoothedRTTMs > 70 || buf > 128*1024:
		desired = 2
	case a.smoothedRTTMs > 30 || buf > 64*1024:
		desired = 3
	}

	now := time.Now()
	if desired < a.tier {
		// Downgrade quickly (after 600ms cooldown) when congestion hits so stream never freezes!
		a.goodStreak = 0
		if now.Sub(a.lastTierChange) >= 600*time.Millisecond {
			a.tier = desired
			a.lastTierChange = now
			t := abrLadder[a.tier]
			return platform.StreamOptions{
				WindowID:   windowID,
				MaxFPS:     t.MaxFPS,
				MaxWidth:   a.width(t),
				Quality:    t.Quality,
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
		cooldown := 2500 * time.Millisecond
		if a.smoothedRTTMs < 20 && buf < 32*1024 && a.tier >= abrStartTier {
			needStreak = 4
			cooldown = 500 * time.Millisecond
		}
		if a.goodStreak >= needStreak && now.Sub(a.lastTierChange) >= cooldown {
			a.tier++
			a.goodStreak = 0
			a.lastTierChange = now
			t := abrLadder[a.tier]
			return platform.StreamOptions{
				WindowID:   windowID,
				MaxFPS:     t.MaxFPS,
				MaxWidth:   a.width(t),
				Quality:    t.Quality,
				ShowCursor: showCursor,
			}, true
		}
	} else {
		a.goodStreak = 0
	}
	return platform.StreamOptions{}, false
}
