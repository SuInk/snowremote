package host

import (
	"testing"

	"anyremote/internal/protocol"
)

func TestInputFeedback(t *testing.T) {
	var f inputFeedback
	ev := protocol.InputEvent{Probe: 4, WindowID: 7}
	f.input(ev, 100)
	f.picture(99, protocol.VideoFrame{WindowID: 7, TimestampUs: 120})
	f.picture(101, protocol.VideoFrame{WindowID: 8, TimestampUs: 130})
	if len(f.take()) != 0 {
		t.Fatal("wrong window or captured before input")
	}
	f.picture(102, protocol.VideoFrame{WindowID: 7, TimestampUs: 140})
	f.picture(103, protocol.VideoFrame{WindowID: 7, TimestampUs: 150})
	marks := f.take()
	if len(marks) != 1 || marks[0] != (protocol.InputFrame{Probe: 4, WindowID: 7, SentUs: 140}) || len(f.take()) != 0 {
		t.Fatal(marks)
	}
	f.input(ev, 200)
	f.picture(3_000_000, protocol.VideoFrame{WindowID: 7, TimestampUs: 3000010})
	if len(f.take()) != 0 {
		t.Fatal("unrelated update on a static screen")
	}
}
