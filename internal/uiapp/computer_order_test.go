package uiapp

import (
	"slices"
	"testing"
)

func TestMoveComputerPutsItBeforeTheOneDroppedOn(t *testing.T) {
	a := &App{configDir: t.TempDir()}
	a.moveComputer("c", "a", []string{"a", "b", "c"})
	if got := a.settings.ComputerOrder; !slices.Equal(got, []string{"c", "a", "b"}) {
		t.Fatalf("order = %v", got)
	}
	// Down the list, and ones not shown now keep their places after.
	a.settings.ComputerOrder = append(a.settings.ComputerOrder, "gone")
	a.moveComputer("c", "b", []string{"c", "a", "b"})
	if got := a.settings.ComputerOrder; !slices.Equal(got, []string{"a", "c", "b", "gone"}) {
		t.Fatalf("order = %v", got)
	}
}

func TestPlaceOfUnplacedGoesLast(t *testing.T) {
	p := orderPlaces([]string{"x", "y"})
	if placeOf(p, "y") != 1 || placeOf(p, "z") != 2 || placeOf(p, "") != 2 {
		t.Fatal("places")
	}
}
