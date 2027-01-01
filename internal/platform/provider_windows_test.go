//go:build windows

package platform

import (
	"testing"

	"anyremote/internal/protocol"
)

// A screen being watched asks for the monitors with each picture, 30 or 60 times a second, for hours.
// Go ends the process at the 2000th callback made for Windows.
func TestWatchingForLong(t *testing.T) {
	p := &winProvider{}
	for range 2500 {
		if len(rawMonitors()) == 0 {
			t.Skip("no monitor here")
		}
		if _, err := p.ListWindows(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWindowsBlockedInputStatus(t *testing.T) {
	p := &winProvider{}
	ok := &inputAttempt{adminLink: &adminLink{}}
	failed := &inputAttempt{adminLink: &adminLink{}, failed: true}
	if p.inputResult(protocol.InputMouseDown, ok, "Studio") != ErrInputBlocked || p.block.recent != "Studio" {
		t.Fatal("missing elevated target")
	}
	if p.inputResult(protocol.InputMouseUp, failed, "") != ErrInputBlocked || p.block.recent != "Studio" {
		t.Fatal("release lost the target")
	}
	if p.inputResult(protocol.InputMouseMove, ok, "") != nil || p.block.recent != "Studio" {
		t.Fatal("move cleared the notice")
	}
	if p.inputResult(protocol.InputKeyDown, ok, "") != nil || p.block.recent != "" {
		t.Fatal("success did not clear the notice")
	}
	if p.inputResult(protocol.InputIMEText, failed, "") != ErrInputBlocked || p.block.recent != "?" {
		t.Fatal("silent rejection")
	}
}
