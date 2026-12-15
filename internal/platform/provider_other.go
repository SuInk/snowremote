//go:build !darwin || ios

package platform

import (
	"context"
	"errors"
	"os"
	"runtime"

	"anyremote/internal/protocol"
)

type fallbackProvider struct {
	hasGUI bool
}

// RunHelper returns at once: there are no helpers here.
func RunHelper(args []string) {}

func NewProvider() (Provider, error) {
	hasGUI := false
	if runtime.GOOS == "windows" {
		hasGUI = true
	} else if os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != "" {
		hasGUI = true
	}
	return &fallbackProvider{hasGUI: hasGUI}, nil
}

func (p *fallbackProvider) Permissions() PermissionStatus {
	return PermissionStatus{
		HasGUI:          p.hasGUI,
		ScreenRecording: p.hasGUI,
		Accessibility:   p.hasGUI,
	}
}

func (p *fallbackProvider) RequestPermissions() {}

func (p *fallbackProvider) LockStatus() ScreenLockStatus {
	return ScreenLockStatus{}
}

func (p *fallbackProvider) UnlockScreen(password string, verifyOnly bool) (bool, error) {
	return false, errors.New("screen unlock is only supported on macOS hosts")
}

func (p *fallbackProvider) SetPreventSleep(enable bool) error {
	return nil
}

func (p *fallbackProvider) ListWindows() ([]protocol.WindowInfo, error) {
	return nil, nil
}

func (p *fallbackProvider) WindowThumbnail(windowID uint32, maxWidth int) ([]byte, int, int, error) {
	return nil, 0, 0, errors.New("window thumbnails are only supported on macOS hosts")
}

func (p *fallbackProvider) FocusWindow(windowID uint32) error {
	return errors.New("window focus adapter not yet active on this OS")
}

func (p *fallbackProvider) ResizeWindow(windowID uint32, width, height float64) error {
	return errors.New("window resize adapter not yet active on this OS")
}

func (p *fallbackProvider) InjectInput(ev protocol.InputEvent) error {
	return errors.New("GUI input adapter not yet active on this OS")
}

func (p *fallbackProvider) ReadClipboard(lastChange int64) (string, int64, bool) {
	return "", lastChange, false
}

func (p *fallbackProvider) WriteClipboard(text string) error {
	return nil
}

func (p *fallbackProvider) StartWindowStream(ctx context.Context, opts StreamOptions, onFrame func(CapturedFrame)) (StreamController, error) {
	return nil, errors.New("GUI window capture adapter not yet active on this OS; CLI terminal mode is fully available")
}

func (p *fallbackProvider) Close() error {
	return nil
}
