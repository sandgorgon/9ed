package main

import (
	"testing"
	"time"

	"github.com/sandgorgon/tui/input"
	"github.com/sandgorgon/tui/tui"
)

// editApp runs a model in a real tui.App, editing the card whose
// title contains title, so keys go through Update and the TextArea
// both, as in 9ed itself.
type editApp struct {
	t   *testing.T
	app *tui.App
	m   *model
}

func newEditApp(t *testing.T, name, content string, card int) *editApp {
	t.Helper()
	m, _ := saveTestModel(t, name, content)
	m.cursor = card
	m.editing = true
	zero := len([]rune(m.cardBody(card)))
	m.gotoLineCursor, m.gotoLineCard = &zero, card
	return &editApp{t: t, app: tui.NewApp(m, 60, 12), m: m}
}

// key sends one key and runs the Cmds it returns, as App.Run would. A
// Cmd still running after a moment (one waiting on a channel, like
// waitForP9Write) is left alone.
func (a *editApp) key(ke input.KeyEvent) {
	a.t.Helper()
	for _, c := range a.app.HandleInput(ke) {
		a.run(c)
	}
}

func (a *editApp) run(c tui.Cmd) {
	if c == nil {
		return
	}
	done := make(chan tui.Msg, 1)
	go func() { done <- c() }()
	var msg tui.Msg
	select {
	case msg = <-done:
	case <-time.After(100 * time.Millisecond):
		return
	}
	switch v := msg.(type) {
	case nil:
	case tui.BatchMsg:
		for _, c := range v {
			a.run(c)
		}
	default:
		a.run(a.app.Dispatch(v))
	}
}

func (a *editApp) dispatch(msg tui.Msg) { a.run(a.app.Dispatch(msg)) }

func (a *editApp) typeText(s string) {
	for _, r := range s {
		a.key(input.KeyEvent{Rune: r})
	}
}

func ctrlKey(r rune) input.KeyEvent { return input.KeyEvent{Rune: r, Mod: input.ModCtrl} }

var shiftLeft = input.KeyEvent{Key: input.KeyLeft, Mod: input.ModShift}

func (a *editApp) body() string { return a.m.cardBody(a.m.cursor) }

func (a *editApp) want(what, body string) {
	a.t.Helper()
	if got := a.body(); got != body {
		a.t.Fatalf("%s: card = %q, want %q", what, got, body)
	}
}

const undoDoc = "# A\n\nalpha\n"

func TestUndoCut(t *testing.T) {
	a := newEditApp(t, "f.md", undoDoc, 0)
	a.typeText("xy")
	a.want("typed", "# A\n\nalpha\nxy")
	a.key(shiftLeft)
	a.key(shiftLeft)
	a.key(ctrlKey('x'))
	a.want("cut", "# A\n\nalpha\n")
	if a.m.register != "xy" {
		t.Fatalf("register = %q, want xy", a.m.register)
	}
	a.key(ctrlKey('z'))
	a.want("undo the cut", "# A\n\nalpha\nxy")
	a.key(ctrlKey('z'))
	a.want("undo typing from before the cut", "# A\n\nalpha\nx")
	a.key(ctrlKey('y'))
	a.key(ctrlKey('y'))
	a.want("redo both", "# A\n\nalpha\n")
}

func TestUndoPaste(t *testing.T) {
	a := newEditApp(t, "f.md", undoDoc, 0)
	a.m.register = "PASTE"
	a.typeText("1")
	a.key(ctrlKey('v'))
	a.want("pasted", "# A\n\nalpha\n1PASTE")
	a.typeText("2")
	a.want("typing lands after the paste", "# A\n\nalpha\n1PASTE2")
	a.key(ctrlKey('z'))
	a.key(ctrlKey('z'))
	a.want("undo typing, then the paste", "# A\n\nalpha\n1")
	a.key(ctrlKey('z'))
	a.want("undo typing from before the paste", undoDoc)
}

func TestPasteReplacesSelectionAsOneUndoStep(t *testing.T) {
	a := newEditApp(t, "f.md", undoDoc, 0)
	a.m.register = "BETA"
	a.key(input.KeyEvent{Key: input.KeyLeft})
	for range 5 {
		a.key(shiftLeft)
	}
	a.key(ctrlKey('v'))
	a.want("pasted over alpha", "# A\n\nBETA\n")
	a.key(ctrlKey('z'))
	a.want("one undo", undoDoc)
}

// TestP9WriteShowsInEditMode: a 9P write to the card being edited
// reaches the TextArea, so the next keystroke builds on it instead of
// putting the old text back.
func TestP9WriteShowsInEditMode(t *testing.T) {
	a := newEditApp(t, "f.md", undoDoc, 0)
	result := make(chan error, 1)
	a.dispatch(p9WriteMsg{gen: a.m.fileGen, cardIdx: 0, content: []byte("# A\n\nfrom a script\n"), result: result})
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	// The cursor keeps its offset (end of the old text), clamped.
	a.typeText("!")
	a.want("typed after the write", "# A\n\nfrom a! script\n")
	a.key(ctrlKey('z'))
	a.key(ctrlKey('z'))
	a.want("undo the keystroke, then the write", undoDoc)
}

// TestSearchJumpInCardKeepsUndo: Ctrl+N to another match in the same
// card moves the cursor without losing the card's undo history.
func TestSearchJumpInCardKeepsUndo(t *testing.T) {
	a := newEditApp(t, "f.md", "# A\n\nfoo one foo two\n", 0)
	a.m.activeSearch = "foo"
	a.typeText("Z")
	a.want("typed", "# A\n\nfoo one foo two\nZ")
	a.key(ctrlKey('n'))
	a.typeText("_")
	a.want("typed at a match", "# A\n\n_foo one foo two\nZ")
	a.key(ctrlKey('z'))
	a.key(ctrlKey('z'))
	a.want("undo both, across the jump", "# A\n\nfoo one foo two\n")
}
