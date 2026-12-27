package uiapp

import "testing"

// Background clipboard sync deduplicates repeated text and does not inject passive clipboard
// items into the transfer/chat message list.
func TestSameComputerClipboardIsNewsOnce(t *testing.T) {
	a := &App{}
	if !a.noteRemoteClipboard("x") || a.noteRemoteClipboard("x") || a.noteRemoteClipboard(" ") {
		t.Fatal("the same text, or none, taken for news")
	}
	a.chatLast = "sent from here"
	if a.noteRemoteClipboard("sent from here") {
		t.Fatal("an echo taken for news")
	}
	if len(a.chatItems) != 0 {
		t.Fatalf("expected 0 chat items from passive clipboard sync, got %d", len(a.chatItems))
	}
}
