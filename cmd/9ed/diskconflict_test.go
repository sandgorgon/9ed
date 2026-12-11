package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sandgorgon/tui/input"
)

var (
	ctrlS = input.KeyEvent{Rune: 's', Mod: input.ModCtrl}
	ctrlL = input.KeyEvent{Rune: 'l', Mod: input.ModCtrl}
)

// press sends a key to Update and runs the Cmd it starts (a save or a
// reload) to completion, feeding its result back in.
func press(t *testing.T, m *model, ke input.KeyEvent) *model {
	t.Helper()
	m, cmd := update(t, m, ke)
	for cmd != nil {
		m, cmd = update(t, m, cmd())
	}
	return m
}

// changeOnDisk rewrites path as another program would, with a
// different size and an mtime that's clearly later.
func changeOnDisk(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

func conflictModel(t *testing.T) (*model, string) {
	t.Helper()
	m, path := saveTestModel(t, "f.md", "# A\n\nalpha\n")
	m.disk = statDisk(m.loc) // as run() records it at startup
	m.setEdited(0, "# A\n\nmine\n")
	changeOnDisk(t, path, "# A\n\nsomeone else's longer change\n")
	return m, path
}

func TestSaveRefusesToOverwriteChangedFile(t *testing.T) {
	m, path := conflictModel(t)
	m = press(t, m, ctrlS)

	if got := readString(t, path); !strings.Contains(got, "someone else") {
		t.Fatalf("disk = %q: the other program's change was overwritten", got)
	}
	if !m.diskConflict || !strings.Contains(m.statusLine(""), "changed on disk") {
		t.Errorf("diskConflict=%v status=%q, want the conflict reported", m.diskConflict, m.statusLine(""))
	}
	if m.cardBody(0) != "# A\n\nmine\n" || !m.hasUnsavedChanges() {
		t.Error("the user's edit was dropped by the refused save")
	}
}

func TestCtrlSAgainOverwrites(t *testing.T) {
	m, path := conflictModel(t)
	m = press(t, m, ctrlS)
	m = press(t, m, ctrlS)
	if got := readString(t, path); got != "# A\n\nmine\n" {
		t.Fatalf("disk = %q after Ctrl+S again, want ours", got)
	}
	if m.diskConflict || m.hasUnsavedChanges() {
		t.Errorf("diskConflict=%v unsaved=%v after overwriting, want both cleared", m.diskConflict, m.hasUnsavedChanges())
	}

	// Our own write is the new baseline: the next save goes through.
	m.setEdited(0, "# A\n\nagain\n")
	m = press(t, m, ctrlS)
	if got := readString(t, path); got != "# A\n\nagain\n" || m.diskConflict {
		t.Errorf("disk = %q conflict=%v, want a normal save after our own write", got, m.diskConflict)
	}
}

func TestCtrlLReloadsAfterConflict(t *testing.T) {
	m, _ := conflictModel(t)
	m = press(t, m, ctrlS)
	m = press(t, m, ctrlL)
	if got := m.cardBody(0); !strings.Contains(got, "someone else") {
		t.Fatalf("card after reload = %q, want the file as on disk", got)
	}
	if m.diskConflict || m.hasUnsavedChanges() {
		t.Error("still conflicted or unsaved after reloading")
	}
}

func TestCtrlLRefusedWithUnsavedEdits(t *testing.T) {
	m, _ := saveTestModel(t, "f.md", "# A\n\nalpha\n")
	m.setEdited(0, "# A\n\nmine\n")
	m = press(t, m, ctrlL)
	if m.cardBody(0) != "# A\n\nmine\n" || m.notice == "" {
		t.Errorf("body=%q notice=%q, want the edit kept and a notice", m.cardBody(0), m.notice)
	}
}

// TestNewFileCreatedElsewhere: a file that didn't exist when 9ed
// opened it, but does by the first save, is a conflict too.
func TestNewFileCreatedElsewhere(t *testing.T) {
	t.Setenv(nsSockEnv, "")
	path := filepath.Join(t.TempDir(), "new.md")
	m := newModel(path, nil, segmenterFor(path, nil), nil, nil, nil)
	m.disk = statDisk(m.loc)
	changeOnDisk(t, path, "# made elsewhere\n")
	m = press(t, m, ctrlS)
	if !m.diskConflict || readString(t, path) != "# made elsewhere\n" {
		t.Errorf("conflict=%v disk=%q, want the other file kept and a conflict", m.diskConflict, readString(t, path))
	}
}

// TestNavIgnoresCtrlLetters: a Ctrl+letter in Nav mode isn't the bare
// letter's action (Ctrl+L isn't 'l', the link picker; Ctrl+N isn't 'n').
func TestNavIgnoresCtrlLetters(t *testing.T) {
	m := newNavTestModel(2)
	for _, r := range "lnpxyrfu" {
		if msg := m.listEvent(input.KeyEvent{Rune: r, Mod: input.ModCtrl}); msg != nil {
			t.Errorf("Ctrl+%c in Nav = %#v, want nothing", r, msg)
		}
	}
	if _, ok := m.listEvent(input.KeyEvent{Rune: 'o', Mod: input.ModCtrl}).(backLinkMsg); !ok {
		t.Error("Ctrl+O in Nav no longer goes back")
	}
}

// TestStatusMessagesComeBeforeKeys: a message is shown before the key
// list, which is wider than most terminals and gets cut off first.
func TestStatusMessagesComeBeforeKeys(t *testing.T) {
	m := newNavTestModel(2)
	m.saveErr = "disk full"
	got := m.statusLine("f.go  (2 cards)  —  j/k: move   q: quit")
	if !strings.HasPrefix(got, "f.go  (2 cards)  save failed: disk full  —  ") {
		t.Errorf("statusLine = %q, want the error right after the file part", got)
	}
	if got := m.statusLine("no separator"); got != "no separator  save failed: disk full" {
		t.Errorf("statusLine without a key list = %q", got)
	}
}
