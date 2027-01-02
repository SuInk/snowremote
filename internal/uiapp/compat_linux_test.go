//go:build linux && !android

package uiapp

import (
	"os"
	"testing"
)

func TestPreferSoftwareGL(t *testing.T) {
	t.Setenv("MYGO_GPU", "")
	if err := os.Unsetenv("MYGO_GPU"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CURRENT_DESKTOP", "ubuntu:GNOME")
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("DISPLAY", ":91")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("GDK_BACKEND", "")
	t.Setenv("GDK_GL", "")
	t.Setenv("LIBGL_ALWAYS_SOFTWARE", "1")
	t.Setenv("GALLIUM_DRIVER", "")
	for _, tc := range []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"ubuntu", nil, true},
		{"llvmpipe", map[string]string{"LIBGL_ALWAYS_SOFTWARE": "", "GALLIUM_DRIVER": "llvmpipe", "GDK_BACKEND": "x11", "XDG_CURRENT_DESKTOP": "gnome"}, true},
		{"auto", map[string]string{"LIBGL_ALWAYS_SOFTWARE": ""}, false},
		{"explicit CPU", map[string]string{"MYGO_GPU": "0"}, false},
		{"explicit GL", map[string]string{"MYGO_GPU": "1"}, false},
		{"explicit empty", map[string]string{"MYGO_GPU": ""}, false},
		{"disabled", map[string]string{"GDK_GL": "disable"}, false},
		{"wayland", map[string]string{"XDG_SESSION_TYPE": "wayland"}, false},
		{"xwayland", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, false},
		{"backend", map[string]string{"GDK_BACKEND": "wayland"}, false},
		{"no display", map[string]string{"DISPLAY": ""}, false},
		{"forwarded", map[string]string{"DISPLAY": "localhost:10.0"}, false},
		{"other desktop", map[string]string{"XDG_CURRENT_DESKTOP": "KDE"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if got := preferSoftwareGL(false); got != tc.want {
				t.Fatalf("preferSoftwareGL(false) = %v, want %v", got, tc.want)
			}
		})
	}

	t.Setenv("LIBGL_ALWAYS_SOFTWARE", "")
	if !preferSoftwareGL(true) {
		t.Fatal("Xvfb without DRI should use GL even when Mesa selects llvmpipe automatically")
	}
	t.Setenv("GALLIUM_DRIVER", "d3d12")
	if preferSoftwareGL(true) {
		t.Fatal("unexpected override of an explicit driver")
	}
}
