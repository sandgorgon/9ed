package main

import (
	"testing"

	"github.com/sandgorgon/tui/tui"
)

func TestWindowTitleFollowsUnsavedState(t *testing.T) {
	var tm tui.Model = newRevertTestModel()
	m := tm.(*model)
	title := func() string { return tm.(tui.WindowTitler).WindowTitle() }
	if got := title(); got != "9ed: f.go" {
		t.Fatalf("WindowTitle = %q, want \"9ed: f.go\"", got)
	}
	m.cursor = 1
	m.setEdited(1, "func Walrus() { /* changed */ }")
	if got := title(); got != "9ed: f.go [unsaved]" {
		t.Errorf("WindowTitle with an edit = %q, want \"9ed: f.go [unsaved]\"", got)
	}
	m.Update(revertMsg{})
	if got := title(); got != "9ed: f.go" {
		t.Errorf("WindowTitle after revert = %q, want \"9ed: f.go\"", got)
	}
}

func TestWindowTitleUsesBaseName(t *testing.T) {
	m := &model{path: "/home/me/src/proj/main.go"}
	if got := m.WindowTitle(); got != "9ed: main.go" {
		t.Errorf("WindowTitle = %q, want \"9ed: main.go\"", got)
	}
}
