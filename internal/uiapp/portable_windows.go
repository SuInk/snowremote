package uiapp

import (
	"os"

	"golang.org/x/sys/windows"
)

func init() {
	// Windows 7 cannot create MyGo's flip-model swap chain. Skip the D3D
	// probe on every window and resize. Leave newer systems and overrides alone.
	if PortableWindows() && windows.RtlGetVersion().BuildNumber < 9200 {
		if _, set := os.LookupEnv("MYGO_GPU"); !set {
			_ = os.Setenv("MYGO_GPU", "0")
		}
	}
}
