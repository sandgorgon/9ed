package main

import (
	"os"
	"strings"
	"testing"

	"github.com/sandgorgon/9ed/notes"

	"github.com/sandgorgon/tui/input"
)

// orphanModel is a saved Markdown file whose sidecar has a note for
// "Old" — a heading since renamed to "New" — and one for "Kept".
func orphanModel(t *testing.T) (*model, string) {
	t.Helper()
	m, path := saveTestModel(t, "f.md", "# New\n\nnew\n\n# Kept\n\nkept\n")
	m.disk = statDisk(m.loc)
	m.notesFile = notes.Parse([]byte("# H1: Old\nflags: todo\nwritten for Old\n\n# H1: Kept\nstill here\n"))
	return m, path
}

func TestOrphanedNotesListed(t *testing.T) {
	m, _ := orphanModel(t)
	got := m.orphanedNotes()
	if len(got) != 1 || got[0].Title != "Old" {
		t.Fatalf("orphanedNotes = %+v, want just Old", got)
	}
	if !strings.Contains(m.navStatusText(false), "1 orphaned note (N)") {
		t.Errorf("status = %q, want the orphan counted", m.navStatusText(false))
	}
}

// TestAttachOrphan: Enter moves the note onto the current card, flags
// and all, and Ctrl+S writes it there.
func TestAttachOrphan(t *testing.T) {
	m, path := orphanModel(t)
	m.cursor = 0 // "New"
	m, _ = update(t, m, startOrphanPickerMsg{})
	if !m.pickingOrphans {
		t.Fatal("picker didn't open")
	}
	m, _ = update(t, m, orphanAttachMsg{})
	if m.pickingOrphans || !m.hasUnsavedChanges() {
		t.Fatalf("picking=%v unsaved=%v, want closed and an unsaved change", m.pickingOrphans, m.hasUnsavedChanges())
	}
	if body, _ := m.notesFile.Get("H1", "New"); body != "written for Old" || !m.notesFile.HasFlag("H1", "New", flagTodo) {
		t.Errorf("New's note = %q, todo %v", body, m.notesFile.HasFlag("H1", "New", flagTodo))
	}
	if len(m.orphanedNotes()) != 0 {
		t.Error("still orphaned after attaching")
	}
	m = press(t, m, ctrlS)
	side, _ := os.ReadFile(path + ".9an")
	if !strings.Contains(string(side), "# H1: New\nflags: todo\nwritten for Old") {
		t.Errorf("sidecar = %q, want the note under New", side)
	}
}

// TestAttachOrphanRefusesAnnotatedCard: a card's own note is never
// overwritten.
func TestAttachOrphanRefusesAnnotatedCard(t *testing.T) {
	m, _ := orphanModel(t)
	m.cursor = 1 // "Kept", which has a note
	m, _ = update(t, m, startOrphanPickerMsg{})
	m, _ = update(t, m, orphanAttachMsg{})
	if !m.pickingOrphans || m.orphanStatus == "" {
		t.Errorf("picking=%v status=%q, want it refused with a reason", m.pickingOrphans, m.orphanStatus)
	}
	if body, _ := m.notesFile.Get("H1", "Kept"); body != "still here" {
		t.Errorf("Kept's note = %q, overwritten", body)
	}
}

// TestDeleteOrphan: d deletes it, which is an unsaved change, and
// Ctrl+S removes it from the sidecar.
func TestDeleteOrphan(t *testing.T) {
	m, path := orphanModel(t)
	m, _ = update(t, m, startOrphanPickerMsg{})
	m, _ = update(t, m, orphanDeleteMsg{})
	if m.pickingOrphans || !m.hasUnsavedChanges() {
		t.Fatalf("picking=%v unsaved=%v, want closed (none left) and unsaved", m.pickingOrphans, m.hasUnsavedChanges())
	}
	m = press(t, m, ctrlS)
	side, _ := os.ReadFile(path + ".9an")
	if strings.Contains(string(side), "Old") || !strings.Contains(string(side), "still here") {
		t.Errorf("sidecar = %q, want Old gone and Kept kept", side)
	}
	if m.hasUnsavedChanges() {
		t.Error("still unsaved after the save")
	}
}

func TestNoOrphansNotice(t *testing.T) {
	m, _ := saveTestModel(t, "f.md", "# A\n")
	m, _ = update(t, m, startOrphanPickerMsg{})
	if m.pickingOrphans || !strings.Contains(m.notice, "no orphaned notes") {
		t.Errorf("picking=%v notice=%q", m.pickingOrphans, m.notice)
	}
}

// TestNKeyOpensOrphanPicker: N in Nav opens it (n is the note editor).
func TestNKeyOpensOrphanPicker(t *testing.T) {
	m, _ := orphanModel(t)
	if msg := m.listEvent(input.KeyEvent{Rune: 'N'}); msg != (startOrphanPickerMsg{}) {
		t.Errorf("N -> %#v, want startOrphanPickerMsg", msg)
	}
}
