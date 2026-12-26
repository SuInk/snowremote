package platform

import "errors"

// Encoders on graphics cards may leave out of the stream which colours it is in, which some decoders
// then guess wrong, and that pictures come in the order they are shown, without which some hold back
// several before the first. plainH264 writes both into the parameter set in Annex-B data.
func plainH264(b []byte) []byte {
	for i := 0; i+3 < len(b); i++ {
		if b[i] != 0 || b[i+1] != 0 || b[i+2] != 1 {
			continue
		}
		switch t := b[i+3] & 0x1f; {
		case t == 7:
			from, to := i+3, i+3
			for to < len(b) && !(to+2 < len(b) && b[to] == 0 && b[to+1] == 0 && b[to+2] <= 1) {
				to++
			}
			set, err := plainSPS(b[from:to])
			if err != nil {
				return b
			}
			return append(append(append([]byte(nil), b[:from]...), set...), b[to:]...)
		case t >= 1 && t <= 5:
			return b
		}
		i += 2
	}
	return b
}

// bitCopier copies bits from one place to another, but for what is skipped or put in.
type bitCopier struct {
	in, out []byte
	at, n   int // bits read, and written
	off     bool
}

func (c *bitCopier) put(v uint64, n int) {
	for i := n - 1; i >= 0; i-- {
		if c.n&7 == 0 {
			c.out = append(c.out, 0)
		}
		c.out[c.n>>3] |= byte(v>>i&1) << (7 - c.n&7)
		c.n++
	}
}

func (c *bitCopier) putUE(v uint64) {
	n := 0
	for (v+1)>>n > 1 {
		n++
	}
	c.put(0, n)
	c.put(v+1, n+1)
}

type spsEnd struct{}

func (c *bitCopier) u(n int) (v uint64) {
	for range n {
		if c.at >= len(c.in)*8 {
			panic(spsEnd{})
		}
		v = v<<1 | uint64(c.in[c.at>>3]>>(7-c.at&7)&1)
		c.at++
	}
	if !c.off {
		c.put(v, n)
	}
	return v
}

func (c *bitCopier) flag() bool { return c.u(1) == 1 }

func (c *bitCopier) ue() uint64 {
	n := 0
	for c.u(1) == 0 {
		if n++; n > 32 {
			panic(spsEnd{})
		}
	}
	return 1<<n - 1 + c.u(n)
}

func (c *bitCopier) se() int {
	v := c.ue()
	if v&1 == 1 {
		return int(v+1) / 2
	}
	return -int(v / 2)
}

func (c *bitCopier) scalingList(n int) {
	last, next := 8, 8
	for range n {
		if next != 0 {
			next = (last + c.se() + 256) & 255
		}
		if next != 0 {
			last = next
		}
	}
}

func (c *bitCopier) hrd() {
	n := c.ue()
	c.u(8)
	for range n + 1 {
		c.ue()
		c.ue()
		c.u(1)
	}
	c.u(20)
}

// plainSPS is a sequence parameter set (without its start code) marked as BT.709 from 16 to 235, as
// toNV12 makes it, with no pictures out of order.
func plainSPS(set []byte) (out []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(spsEnd); !ok {
				panic(r)
			}
			out, err = nil, errors.New("a cut parameter set")
		}
	}()
	var raw []byte
	for i, v := range set {
		if i >= 2 && v == 3 && set[i-1] == 0 && set[i-2] == 0 {
			continue
		}
		raw = append(raw, v)
	}
	c := &bitCopier{in: raw}
	c.u(8)
	profile := c.u(8)
	c.u(16)
	c.ue()
	switch profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		chroma := c.ue()
		if chroma == 3 {
			c.u(1)
		}
		c.ue()
		c.ue()
		c.u(1)
		if c.flag() {
			lists := 8
			if chroma == 3 {
				lists = 12
			}
			for i := range lists {
				if c.flag() {
					c.scalingList(map[bool]int{true: 16, false: 64}[i < 6])
				}
			}
		}
	}
	c.ue()
	switch c.ue() {
	case 0:
		c.ue()
	case 1:
		c.u(1)
		c.se()
		c.se()
		for range c.ue() {
			c.se()
		}
	}
	refs := c.ue()
	c.u(1)
	c.ue()
	c.ue()
	if !c.flag() {
		c.u(1)
	}
	c.u(1)
	if c.flag() {
		for range 4 {
			c.ue()
		}
	}

	c.off = true
	vui := c.flag()
	c.off = false
	c.put(1, 1)
	// each is a part that is there or not
	part := func(f func()) {
		if !vui {
			c.put(0, 1)
		} else if c.flag() {
			f()
		}
	}
	part(func() {
		if c.u(8) == 255 {
			c.u(32)
		}
	})
	part(func() { c.u(1) })
	if vui {
		c.off = true
		if c.flag() {
			c.u(4)
			if c.flag() {
				c.u(24)
			}
		}
		c.off = false
	}
	c.put(1, 1)
	c.put(5, 3) // of no kind of television
	c.put(0, 1) // 16 to 235
	c.put(1, 1)
	c.put(0x010101, 24) // BT.709: primaries, curve, matrix
	part(func() { c.ue(); c.ue() })
	part(func() { c.u(32); c.u(32); c.u(1) })
	hrd := false
	part(func() { hrd = true; c.hrd() })
	part(func() { hrd = true; c.hrd() })
	if hrd {
		c.u(1)
	}
	if vui {
		c.u(1)
	} else {
		c.put(0, 1)
	}
	c.off = true
	limits := vui && c.flag()
	c.off = false
	c.put(1, 1)
	if limits {
		c.u(1)
		for range 4 {
			c.ue()
		}
		c.off = true
		c.ue()
		c.off = false
		c.putUE(0)
		c.ue()
	} else {
		c.put(1, 1) // what the standard takes when nothing is said
		for _, v := range []uint64{2, 1, 16, 16} {
			c.putUE(v)
		}
		c.putUE(0)            // pictures out of order
		c.putUE(max(1, refs)) // pictures kept
	}
	c.put(1, 1) // the end

	for i, v := range c.out {
		if n := len(out); i >= 2 && v <= 3 && out[n-1] == 0 && out[n-2] == 0 {
			out = append(out, 3)
		}
		out = append(out, v)
	}
	return out, nil
}
