package platform

import "testing"

func TestEncoderBrand(t *testing.T) {
	for name, want := range map[string]string{
		"NVIDIA H.264 Encoder MFT":                  "NVIDIA NVENC",
		"AMDh264Encoder":                            "AMD AMF",
		"Intel® Quick Sync Video H.264 Encoder MFT": "Intel Quick Sync",
		"H264 Encoder MFT":                          "H264 Encoder",
		"":                                          "",
	} {
		if got := encoderBrand(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}
