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

var abrLadder = []abrTier{
	{MaxFPS: 12, MaxWidth: 960, Quality: 40},  // Tier 0: Severe congestion / elevator / >320ms RTT
	{MaxFPS: 20, MaxWidth: 1280, Quality: 55}, // Tier 1: Weak 4G / DERP relay / 150..320ms RTT
	{MaxFPS: 30, MaxWidth: 1680, Quality: 70}, // Tier 2: Moderate WAN / Wi-Fi / 55..150ms RTT
	{MaxFPS: 60, MaxWidth: 2300, Quality: 82}, // Tier 3: LAN / Strong 5G / <55ms RTT
}

// adaptiveController adjusts capture resolution, FPS, and JPEG quality smoothly based on
// live end-to-end FrameAck delivery latency and SCTP queue backpressure.
type adaptiveController struct {
	mu             sync.Mutex
	enabled        bool
	tier           int
	smoothedRTTMs  float64
	lastTierChange time.Time
	goodStreak     int
}

func newAdaptiveController(enabled bool) *adaptiveController {
	return &adaptiveController{
		enabled:        enabled,
		tier:           2, // Start conservatively at Tier 2 (30fps 1680px Q70) for fast initial paint!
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
		MaxWidth:   t.MaxWidth,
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

	desired := 3
	switch {
	case a.smoothedRTTMs > 320 || sctpBufferedBytes > 512*1024:
		desired = 0
	case a.smoothedRTTMs > 150 || sctpBufferedBytes > 220*1024:
		desired = 1
	case a.smoothedRTTMs > 55 || sctpBufferedBytes > 96*1024:
		desired = 2
	default:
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
				MaxWidth:   t.MaxWidth,
				Quality:    t.Quality,
				ShowCursor: showCursor,
			}, true
		}
		return platform.StreamOptions{}, false
	}

	if desired > a.tier {
		// Upgrade cautiously after sustained low latency (avoid oscillation on jittery links)
		a.goodStreak++
		if a.goodStreak >= 12 && now.Sub(a.lastTierChange) >= 2500*time.Millisecond {
			a.tier++
			a.goodStreak = 0
			a.lastTierChange = now
			t := abrLadder[a.tier]
			return platform.StreamOptions{
				WindowID:   windowID,
				MaxFPS:     t.MaxFPS,
				MaxWidth:   t.MaxWidth,
				Quality:    t.Quality,
				ShowCursor: showCursor,
			}, true
		}
	} else {
		a.goodStreak = 0
	}
	return platform.StreamOptions{}, false
}
