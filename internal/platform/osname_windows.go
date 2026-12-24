package platform

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func systemName() string {
	v := windows.RtlGetVersion()
	name := fmt.Sprintf("Windows %d", v.MajorVersion)
	if v.MajorVersion == 10 && v.BuildNumber >= 22000 { // 11 still calls itself 10
		name = "Windows 11"
	}
	return fmt.Sprintf("%s %d", name, v.BuildNumber)
}
