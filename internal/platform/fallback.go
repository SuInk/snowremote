//go:build (!darwin || ios) && !windows

package platform

import (
	"context"
	"errors"

	"anyremote/internal/protocol"
)

// fallbackProvider is a host with no screen adapter: only the terminal works.
type fallbackProvider struct {
	hasGUI bool
	// reason, when set, is why there is no screen, given in place of the generic errors.
	reason string
}

func (p *fallbackProvider) err(generic string) error {
	if p.reason != "" {
		return errors.New(p.reason)
	}
	return errors.New(generic)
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
	return nil, 0, 0, p.err("window thumbnails are only supported on macOS hosts")
}

func (p *fallbackProvider) FocusWindow(windowID uint32) error {
	return p.err("window focus adapter not yet active on this OS")
}

func (p *fallbackProvider) ResizeWindow(windowID uint32, width, height float64) error {
	return p.err("window resize adapter not yet active on this OS")
}

func (p *fallbackProvider) InjectInput(ev protocol.InputEvent) error {
	return p.err("GUI input adapter not yet active on this OS")
}

func (p *fallbackProvider) ReadClipboard(lastChange int64) (string, int64, bool) {
	return "", lastChange, false
}

func (p *fallbackProvider) WriteClipboard(text string) error {
	return nil
}

func (p *fallbackProvider) StartWindowStream(ctx context.Context, opts StreamOptions, onFrame func(CapturedFrame)) (StreamController, error) {
	return nil, p.err("GUI window capture adapter not yet active on this OS; CLI terminal mode is fully available")
}

func (p *fallbackProvider) Close() error {
	return nil
}
