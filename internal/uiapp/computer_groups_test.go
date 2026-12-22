package uiapp

import (
	"slices"
	"testing"
)

func TestComputerGroups(t *testing.T) {
	a := &App{configDir: t.TempDir()}
	a.addGroup(" 家里 ", "m1")
	a.addGroup("公司", "")
	if !slices.Equal(a.settings.ComputerGroups, []string{"家里", "公司"}) || a.groupOf("m1") != "家里" {
		t.Fatalf("add: %v %v", a.settings.ComputerGroups, a.settings.GroupOf)
	}
	a.moveToGroup("m2", "公司")
	a.toggleGroupFold("公司")
	a.renameGroup("公司", "办公室")
	if a.groupOf("m2") != "办公室" || !a.groupFolded("办公室") || slices.Contains(a.settings.ComputerGroups, "公司") {
		t.Fatalf("rename: %v %v %v", a.settings.ComputerGroups, a.settings.GroupOf, a.settings.FoldedGroups)
	}
	// Renamed to another group's name: the two become one.
	a.renameGroup("办公室", "家里")
	if !slices.Equal(a.settings.ComputerGroups, []string{"家里"}) || a.groupOf("m2") != "家里" {
		t.Fatalf("merge: %v %v", a.settings.ComputerGroups, a.settings.GroupOf)
	}
	// Deleted: its computers go back to none.
	a.deleteGroup("家里")
	if len(a.settings.ComputerGroups) != 0 || a.groupOf("m1") != "" || a.groupOf("m2") != "" {
		t.Fatalf("delete: %v %v", a.settings.ComputerGroups, a.settings.GroupOf)
	}
	a.moveToGroup("m1", "")
	a.addGroup("  ", "m1")
	if len(a.settings.ComputerGroups) != 0 {
		t.Fatal("blank name made a group")
	}
}
