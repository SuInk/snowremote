package uiapp

import (
	"reflect"
	"testing"

	"anyremote/internal/protocol"
)

// The same cases as the phones' SavedTerminalsTests.swift and SavedTerminalsTest.kt.
func TestSavedTerminals(t *testing.T) {
	s := func(id, title string, running bool) protocol.TermSessionInfo {
		return protocol.TermSessionInfo{SessionID: id, Title: title, Running: running}
	}
	got := savedTerminals([]protocol.TermSessionInfo{s("a", "终端", true), s("b", "Claude", true), s("c", "旧的", false), s("d", "", true)})
	if want := []SavedTerminal{{"a", "终端 1"}, {"b", "Claude"}, {"d", "终端 2"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	var many []protocol.TermSessionInfo
	for _, id := range "abcdefghij" {
		many = append(many, s(string(id), string(id), true))
	}
	if got := savedTerminals(many); len(got) != 8 || got[0].ID != "c" || got[7].ID != "j" {
		t.Fatalf("not the newest 8: %v", got)
	}
}

// All of a computer's terminals ended: nothing is left to go back to.
func TestEndedTerminalsAreForgotten(t *testing.T) {
	a := newTestApp(t)
	snap := protocol.StateSnapshot{Host: protocol.HostInfo{HostID: "h"}, Sessions: []protocol.TermSessionInfo{{SessionID: "a", Running: true}}}
	a.rememberTerminals(snap)
	if len(a.settings.LastTerminals["h"]) != 1 {
		t.Fatalf("not kept: %v", a.settings.LastTerminals)
	}
	snap.Sessions[0].Running = false
	a.rememberTerminals(snap)
	if _, ok := a.settings.LastTerminals["h"]; ok {
		t.Fatalf("still kept: %v", a.settings.LastTerminals)
	}
}
