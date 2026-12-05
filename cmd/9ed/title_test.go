package main

import (
	"testing"

	"github.com/sandgorgon/tui/tui"
)

// titleSet returns the window title a Cmd (possibly a Batch) sets, if
// any. Only for Cmds known not to block, such as Update's.
func titleSet(cmd tui.Cmd) (string, bool) {
	if cmd == nil {
		return "", false
	}
	switch msg := cmd().(type) {
	case tui.TitleMsg:
		return msg.Title, true
	case tui.BatchMsg:
		for _, c := range msg {
			if title, ok := titleSet(c); ok {
				return title, true
			}
		}
	}
	return "", false
}

type noopMsg struct{}

func TestWindowTitleFollowsUnsavedState(t *testing.T) {
	m := newRevertTestModel()
	m.Init() // its Cmd blocks on the 9P channels; only shownTitle matters here
	if m.shownTitle != "9ed: f.go" {
		t.Fatalf("Init title = %q, want \"9ed: f.go\"", m.shownTitle)
	}

	step := func(msg tui.Msg, want string) {
		t.Helper()
		_, cmd := m.Update(msg)
		title, ok := titleSet(cmd)
		switch {
		case want == "" && ok:
			t.Errorf("%T set title %q, want no change", msg, title)
		case want != "" && (!ok || title != want):
			t.Errorf("%T set title %q (%v), want %q", msg, title, ok, want)
		}
	}
	step(noopMsg{}, "")
	m.cursor = 1
	m.setEdited(1, "func Walrus() { /* changed */ }")
	step(noopMsg{}, "9ed: f.go [unsaved]")
	step(noopMsg{}, "")
	step(revertMsg{}, "9ed: f.go")
}

func TestWindowTitleUsesBaseName(t *testing.T) {
	m := &model{path: "/home/me/src/proj/main.go"}
	if got := m.windowTitle(); got != "9ed: main.go" {
		t.Errorf("windowTitle = %q, want \"9ed: main.go\"", got)
	}
}
