package uiapp

import "testing"

// Asked every few seconds, the computer answers with the same text: it is news only once.
func TestSameComputerClipboardIsNewsOnce(t *testing.T) {
	a := &App{}
	if !a.noteRemoteClipboard("x") || a.noteRemoteClipboard("x") || a.noteRemoteClipboard(" ") {
		t.Fatal("the same text, or none, taken for news")
	}
	a.chatLast = "sent from here"
	if a.noteRemoteClipboard("sent from here") {
		t.Fatal("an echo taken for news")
	}
	if len(a.chatItems) != 1 {
		t.Fatalf("%d items", len(a.chatItems))
	}
}
