package protocol

import "testing"

func TestWithFitOnlyForDisplays(t *testing.T) {
	d := StartWindowStreamRequest{WindowID: DisplayStreamFlag | 3}.WithFit(393, 852)
	if d.FitWidth != 393 || d.FitHeight != 852 {
		t.Fatalf("display: %+v", d)
	}
	if w := (StartWindowStreamRequest{WindowID: 42}).WithFit(393, 852); w.FitWidth != 0 || w.FitHeight != 0 {
		t.Fatalf("window: %+v", w)
	}
	if z := d.WithFit(0, 852); z.FitWidth != 0 || z.FitHeight != 0 {
		t.Fatalf("no shape: %+v", z)
	}
}
