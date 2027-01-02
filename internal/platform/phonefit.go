package platform

import "time"

// Where the phone-shaped part of a screen is (跟随手机 on a computer that can't make a screen of its
// own for it): the middle of the display, with the window in front put into it.

type fitRect struct{ x, y, w, h int }

func (r fitRect) right() int  { return r.x + r.w }
func (r fitRect) bottom() int { return r.y + r.h }

func (r fitRect) contains(o fitRect) bool {
	return o.x >= r.x && o.y >= r.y && o.right() <= r.right() && o.bottom() <= r.bottom()
}

// phoneRegion is the part of a display with the shape of a device's screen: as large as goes, in
// the middle, down to the taskbar at the bottom. The display itself for a shape that isn't one.
func phoneRegion(display fitRect, width, height int) fitRect {
	if width <= 0 || height <= 0 || display.w <= 0 || display.h <= 0 {
		return display
	}
	shape := min(2.5, max(0.4, float64(width)/float64(height)))
	w, h := int(float64(display.h)*shape+0.5), display.h
	if w > display.w {
		w, h = display.w, int(float64(display.w)/shape+0.5)
	}
	w, h = min(display.w, w&^1), min(display.h, h&^1)
	return fitRect{display.x + (display.w-w)/2, display.bottom() - h, w, h}
}

// widerRegion is base made to take a window that won't go as small: wider, or taller, by no more
// than the window needs.
func widerRegion(base, display, win fitRect) fitRect {
	w, h := min(display.w, max(base.w, win.w)), min(display.h, max(base.h, win.h))
	if w == base.w && h == base.h {
		return base
	}
	x := base.x + (base.w-w)/2
	x = max(display.x, min(x, display.right()-w))
	return fitRect{x, display.bottom() - h, w, h}
}

// putInto is where a window goes to be all in area; its top and left are, when it is larger.
func putInto(area, win fitRect) fitRect {
	win.x = max(area.x, min(win.x, area.right()-win.w))
	win.y = max(area.y, min(win.y, area.bottom()-win.h))
	return win
}

// overlap is the part two rectangles share.
func (r fitRect) overlap(o fitRect) fitRect {
	x, y := max(r.x, o.x), max(r.y, o.y)
	return fitRect{x, y, max(0, min(r.right(), o.right())-x), max(0, min(r.bottom(), o.bottom())-y)}
}

// clampMonitorOverhang trims minor edge overhangs (up to maxOverhang pixels, e.g. maximized or
// edge-snapped Win32 borders) to a monitor's bounds so single-output DXGI capture stays usable.
func clampMonitorOverhang(seen, monitor fitRect, maxOverhang int) (fitRect, bool) {
	clipped := monitor.overlap(seen)
	if clipped.w > 0 && clipped.h > 0 && clipped.w >= seen.w-maxOverhang && clipped.h >= seen.h-maxOverhang {
		return clipped, true
	}
	return seen, false
}

// trimTaskbarEdge trims `seen` when a docked Windows taskbar overlaps only a narrow edge strip
// (<=144px top/bottom or <=192px left/right for up to 250%-300% HiDPI, leaving >=80% visible).
func trimTaskbarEdge(seen, overlap fitRect) (fitRect, bool) {
	if overlap.w == seen.w && overlap.h <= 144 && seen.h-overlap.h >= seen.h*4/5 {
		if overlap.bottom() == seen.bottom() {
			seen.h -= overlap.h
			return seen, true
		}
		if overlap.y == seen.y {
			seen.y += overlap.h
			seen.h -= overlap.h
			return seen, true
		}
	}
	if overlap.h == seen.h && overlap.w <= 192 && seen.w-overlap.w >= seen.w*4/5 {
		if overlap.right() == seen.right() {
			seen.w -= overlap.w
			return seen, true
		}
		if overlap.x == seen.x {
			seen.x += overlap.w
			seen.w -= overlap.w
			return seen, true
		}
	}
	return seen, false
}

// Windows sizes the foreground window asynchronously. An app can restore its
// old height after that request even though the taskbar work area hasn't changed.
type fitRetry struct {
	start, next time.Time
	attempts    int
}

func (r *fitRetry) begin(now time.Time) {
	*r = fitRetry{start: now, next: now.Add(400 * time.Millisecond)}
}

// Only fill a bottom gap while the app is settling. Leave moved and narrower
// windows alone, and never keep fighting an app that limits its own height.
func (r *fitRetry) bottomGap(now time.Time, area, seen fitRect) bool {
	if r.start.IsZero() || now.Before(r.next) || now.Sub(r.start) > 5*time.Second || r.attempts >= 3 {
		return false
	}
	near := func(a, b int) bool { return a-b <= 2 && b-a <= 2 }
	if !near(seen.x, area.x) || !near(seen.y, area.y) || !near(seen.right(), area.right()) || seen.bottom() >= area.bottom()-2 {
		return false
	}
	r.attempts++
	r.next = now.Add(time.Second << (r.attempts - 1))
	return true
}
