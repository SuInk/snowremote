package platform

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
