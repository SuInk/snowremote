//go:build linux && !android

package uiapp

import (
	"os"
	"strings"
)

func init() {
	_, err := os.Stat("/dev/dri")
	if preferSoftwareGL(os.IsNotExist(err)) {
		// On GNOME X11 with Mesa software rendering, the Cairo drawing area
		// can keep showing a stale or transparent frame after a tray restore.
		// Ask MyGo to use GtkGLArea even on the CPU, before the first window.
		_ = os.Setenv("MYGO_GPU", "1")
	}
}

func preferSoftwareGL(noDRI bool) bool {
	if _, set := os.LookupEnv("MYGO_GPU"); set || os.Getenv("GDK_GL") != "" {
		return false
	}
	if os.Getenv("XDG_SESSION_TYPE") != "x11" || os.Getenv("WAYLAND_DISPLAY") != "" ||
		!strings.HasPrefix(os.Getenv("DISPLAY"), ":") {
		return false
	}
	if backend := os.Getenv("GDK_BACKEND"); backend != "" && backend != "x11" {
		return false
	}
	// Xvfb can select llvmpipe without either variable. Keep MyGo's
	// default probe on ordinary desktops with DRM devices: rendering
	// every frame with software GL can be expensive.
	software, driver := os.Getenv("LIBGL_ALWAYS_SOFTWARE"), os.Getenv("GALLIUM_DRIVER")
	if software != "1" && driver != "llvmpipe" && !(noDRI && software == "" && driver == "") {
		return false
	}
	for _, desktop := range strings.Split(os.Getenv("XDG_CURRENT_DESKTOP"), ":") {
		if strings.EqualFold(desktop, "GNOME") {
			return true
		}
	}
	return false
}
