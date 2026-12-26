package platform

import "strings"

// encoderBrand is what people know a graphics card's encoder by, from the name its driver gives it:
// "NVIDIA H.264 Encoder MFT" is NVIDIA NVENC. One not known keeps its name.
func encoderBrand(name string) string {
	low := strings.ToLower(name)
	for _, b := range [][2]string{{"nvidia", "NVIDIA NVENC"}, {"amd", "AMD AMF"}, {"intel", "Intel Quick Sync"}, {"qualcomm", "Qualcomm"}, {"qcom", "Qualcomm"}} {
		if strings.HasPrefix(low, b[0]) {
			return b[1]
		}
	}
	return strings.TrimSpace(strings.TrimSuffix(name, "MFT"))
}
