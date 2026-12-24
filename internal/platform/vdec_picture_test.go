//go:build !ios && !android

package platform

import "testing"

func TestCopyNV12(t *testing.T) {
	// 5×3 shown, of rows 8 apart and 4 of them, as decoders pad pictures.
	src := make([]byte, 8*4+8*2)
	for i := range src {
		src[i] = byte(i)
	}
	pic := VideoPicture{Y: make([]byte, 1), UV: make([]byte, 100)}
	if err := copyNV12(&pic, src, 8, 4, 5, 3, true); err != nil {
		t.Fatal(err)
	}
	if pic.W != 5 || pic.H != 3 || pic.YStride != 5 || pic.UVStride != 6 || !pic.BT709 || len(pic.Y) != 15 || len(pic.UV) != 12 {
		t.Fatalf("%+v", pic)
	}
	if pic.Y[4] != 4 || pic.Y[5] != 8 || pic.Y[14] != 20 || pic.UV[0] != 32 || pic.UV[5] != 37 || pic.UV[6] != 40 {
		t.Fatalf("Y %v UV %v", pic.Y, pic.UV)
	}
	for _, bad := range []struct{ stride, rows, w, h int }{{4, 4, 5, 3}, {8, 2, 5, 3}, {8, 4, 5, 9}, {8, 40, 5, 3}, {8, 4, 0, 3}} {
		if copyNV12(&pic, src, bad.stride, bad.rows, bad.w, bad.h, true) == nil {
			t.Errorf("took %+v", bad)
		}
	}
}

func TestCapH264Level(t *testing.T) {
	high := []byte{0, 0, 0, 1, 0x67, 100, 0, 52, 9, 0, 0, 0, 1, 0x65, 1, 2, 60, 60}
	want := append([]byte(nil), high...)
	want[7] = 51
	capH264Level(high)
	if string(high) != string(want) {
		t.Errorf("got %v, want %v", high, want)
	}
	low := []byte{0, 0, 0, 1, 0x67, 100, 0, 42, 9, 0, 0, 1, 0x65, 1, 2, 3}
	capH264Level(low)
	if low[7] != 42 {
		t.Errorf("a level of 4.2 became %d", low[7])
	}
	later := []byte{0, 0, 0, 1, 0x41, 9, 9, 99, 0, 0, 1, 0x67, 9, 9, 99, 9}
	capH264Level(later)
	if later[7] != 99 || later[14] != 99 {
		t.Errorf("changed a picture without settings: %v", later)
	}
	capH264Level([]byte{0, 0, 1, 0x67, 100})
}
