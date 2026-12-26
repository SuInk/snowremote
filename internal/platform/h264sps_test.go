package platform

import (
	"bytes"
	"testing"
)

// spsBits writes a parameter set as encoders do, without VUI or with all of it.
func spsBits(vui bool) []byte {
	c := &bitCopier{}
	c.put(0x67, 8)
	c.put(100, 8)
	c.put(0, 8)
	c.put(51, 8)
	for _, v := range []uint64{0, 1, 0, 0} { // which, 4:2:0, 8 bits
		c.putUE(v)
	}
	c.put(0, 2) // nothing lossless, no scaling lists
	c.putUE(4)
	c.putUE(0) // order by count
	c.putUE(4)
	c.putUE(2) // kept pictures
	c.put(0, 1)
	c.putUE(239)
	c.putUE(134)
	c.put(3, 2)
	c.put(1, 1) // cropped
	for _, v := range []uint64{0, 0, 0, 4} {
		c.putUE(v)
	}
	if !vui {
		c.put(0, 1)
	} else {
		c.put(1, 1)
		c.put(1, 1)
		c.put(1, 8) // square pixels
		c.put(0, 1)
		c.put(1, 1) // a kind of video, but no colours
		c.put(5<<2, 5)
		c.put(0, 1)
		c.put(1, 1) // timing, with zeros enough for a start code
		c.put(1, 32)
		c.put(120, 32)
		c.put(1, 1)
		c.put(1, 1) // HRD
		c.putUE(0)
		c.put(0, 8)
		c.putUE(99)
		c.putUE(99)
		c.put(0, 1)
		c.put(0, 20)
		c.put(0, 1)
		c.put(0, 1)
		c.put(0, 1)
		c.put(1, 1) // limits, with pictures out of order
		c.put(1, 1)
		for _, v := range []uint64{0, 0, 11, 11, 2, 4} {
			c.putUE(v)
		}
	}
	c.put(1, 1)
	var out []byte
	for _, v := range c.out {
		if n := len(out); n >= 2 && v <= 3 && out[n-1] == 0 && out[n-2] == 0 {
			out = append(out, 3)
		}
		out = append(out, v)
	}
	return out
}

func TestPlainSPS(t *testing.T) {
	for _, vui := range []bool{false, true} {
		in := spsBits(vui)
		out, err := plainSPS(in)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(in, out) {
			t.Fatalf("vui %v: nothing changed", vui)
		}
		for _, code := range [][]byte{{0, 0, 0}, {0, 0, 1}, {0, 0, 2}} {
			if bytes.Contains(out, code) {
				t.Fatalf("vui %v: a start code inside: %x", vui, out)
			}
		}
		// What it writes it reads, and leaves.
		again, err := plainSPS(out)
		if err != nil || !bytes.Equal(again, out) {
			t.Fatalf("vui %v: %x became %x: %v", vui, out, again, err)
		}
		for n := range in {
			_, _ = plainSPS(in[:n]) // must not panic
		}
	}
}

// Only the parameter set of a picture changes.
func TestPlainH264(t *testing.T) {
	code := []byte{0, 0, 0, 1}
	pps, slice := []byte{0x68, 0xee, 0x3c, 0x80}, []byte{0x65, 0x88, 0x84, 0, 0x21}
	in := bytes.Join([][]byte{nil, spsBits(false), pps, slice}, code)
	set, _ := plainSPS(spsBits(false))
	if got, want := plainH264(in), bytes.Join([][]byte{nil, set, pps, slice}, code); !bytes.Equal(got, want) {
		t.Errorf("%x\nnot %x", got, want)
	}
	rest := bytes.Join([][]byte{nil, slice}, code)
	if got := plainH264(rest); !bytes.Equal(got, rest) {
		t.Errorf("a picture without a parameter set changed: %x", got)
	}
}
