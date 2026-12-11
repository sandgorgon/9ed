package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sandgorgon/9ed/deck"
	"github.com/sandgorgon/tui/tui"
)

// saveTestModel opens a real file in a temp dir, outside any 9sh
// namespace, so saves go to disk.
func saveTestModel(t *testing.T, name, content string) (*model, string) {
	t.Helper()
	t.Setenv(nsSockEnv, "")
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	seg := segmenterFor(path, nil)
	return newModel(path, []byte(content), seg, seg.Segment([]byte(content)), nil, nil), path
}

func update(t *testing.T, m *model, msg tui.Msg) (*model, tui.Cmd) {
	t.Helper()
	mm, cmd := m.Update(msg)
	return mm.(*model), cmd
}

func readString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestStaleSaveAfterOpenFileIsIgnored: a save that finishes after a
// link has replaced the open file must not make the old file's content
// the new file's (the next save would then write it there).
func TestStaleSaveAfterOpenFileIsIgnored(t *testing.T) {
	m, aPath := saveTestModel(t, "a.md", "# A\n\nalpha\n")
	save := m.requestSave()

	bPath := filepath.Join(filepath.Dir(aPath), "b.md")
	bSrc := []byte("# B\n\nbeta\n")
	if err := os.WriteFile(bPath, bSrc, 0o644); err != nil {
		t.Fatal(err)
	}
	seg := segmenterFor(bPath, nil)
	m.openFile(resolveArg(bPath), bSrc, seg, seg.Segment(bSrc))

	m, _ = update(t, m, save())
	if string(m.src) != string(bSrc) {
		t.Fatalf("m.src = %q after a stale save, want b.md's %q", m.src, bSrc)
	}
	if m.saving {
		t.Error("saving still true after the stale save finished")
	}
	if got := readString(t, bPath); got != string(bSrc) {
		t.Errorf("b.md on disk = %q, want untouched %q", got, bSrc)
	}
}

// TestEditDuringSaveIsKept: typing while a save runs must not be
// thrown away when the save finishes.
func TestEditDuringSaveIsKept(t *testing.T) {
	m, path := saveTestModel(t, "f.md", "# A\n\nalpha\n")
	m.setEdited(0, "# A\n\nfirst\n")
	save := m.requestSave()
	m.setEdited(0, "# A\n\nsecond\n") // typed while the save runs

	m, _ = update(t, m, save())
	if got := readString(t, path); got != "# A\n\nfirst\n" {
		t.Fatalf("disk = %q, want the content the save started with", got)
	}
	if got := m.cardBody(0); got != "# A\n\nsecond\n" {
		t.Fatalf("card body = %q, want the edit typed during the save kept", got)
	}
	if !m.hasUnsavedChanges() {
		t.Fatal("the edit typed during the save should still be unsaved")
	}

	m, _ = update(t, m, m.requestSave()())
	if got := readString(t, path); got != "# A\n\nsecond\n" {
		t.Fatalf("disk after the next save = %q, want the later edit", got)
	}
	if m.hasUnsavedChanges() {
		t.Error("still unsaved after a clean save")
	}
}

// TestNoteEditDuringSaveIsKept is TestEditDuringSaveIsKept for a note.
func TestNoteEditDuringSaveIsKept(t *testing.T) {
	m, _ := saveTestModel(t, "f.md", "# A\n\nalpha\n")
	save := m.requestSave()
	m, _ = update(t, m, noteChangedMsg{value: "typed during the save"})
	m, _ = update(t, m, save())
	if !m.noteEdited[0] {
		t.Fatal("a note typed during the save lost its unsaved mark")
	}
}

// TestSecondSaveWaitsForFirst: Ctrl+S while a save runs queues another
// save instead of racing it, and the queued one writes the newer text.
func TestSecondSaveWaitsForFirst(t *testing.T) {
	m, path := saveTestModel(t, "f.md", "# A\n\nalpha\n")
	m.setEdited(0, "# A\n\nfirst\n")
	first := m.requestSave()
	m.setEdited(0, "# A\n\nsecond\n")
	if cmd := m.requestSave(); cmd != nil {
		t.Fatal("a second save started while the first was still running")
	}

	m, next := update(t, m, first())
	if next == nil {
		t.Fatal("the queued save didn't start when the first finished")
	}
	m, _ = update(t, m, next())
	if got := readString(t, path); got != "# A\n\nsecond\n" {
		t.Fatalf("disk = %q, want the newer text from the queued save", got)
	}
	if m.hasUnsavedChanges() {
		t.Error("still unsaved after both saves finished")
	}
}

// TestSaveAndQuitKeepsEditsMadeDuringSave: save-and-quit doesn't quit
// if something changed while the save ran (a write over 9P, say).
func TestSaveAndQuitKeepsEditsMadeDuringSave(t *testing.T) {
	m, _ := saveTestModel(t, "f.md", "# A\n\nalpha\n")
	m.setEdited(0, "# A\n\nfirst\n")
	m.quitAfterSave = true
	save := m.requestSave()
	m.setEdited(0, "# A\n\nsecond\n")
	if _, cmd := update(t, m, save()); cmd != nil {
		t.Fatal("quit even though an edit made during the save isn't on disk")
	}
}

// TestOpenFileResetsDocScroll: the document view's scroll position
// belongs to the file it was in, not the next one a link opens.
func TestOpenFileResetsDocScroll(t *testing.T) {
	m, _ := saveTestModel(t, "f.md", "# A\n\nalpha\n")
	m.docTop, m.docCursor = 40, 3
	src := []byte("# B\n")
	m.openFile(resolveArg("b.md"), src, deck.MarkdownSegmenter{}, deck.MarkdownSegmenter{}.Segment(src))
	if m.docTop != 0 || m.docCursor != -1 {
		t.Errorf("docTop, docCursor = %d, %d after openFile, want 0, -1", m.docTop, m.docCursor)
	}
}

// TestStaleSaveFailureNotBlamedOnNewFile: the old file's failed save is
// reported as a notice naming that file, not as the new file's own
// "save failed".
func TestStaleSaveFailureNotBlamedOnNewFile(t *testing.T) {
	t.Setenv(nsSockEnv, "")
	dir := t.TempDir()
	gone := filepath.Join(dir, "missing-dir", "a.md") // its directory doesn't exist, so saving fails
	src := []byte("# A\n")
	m := newModel(gone, src, deck.MarkdownSegmenter{}, deck.MarkdownSegmenter{}.Segment(src), nil, nil)
	save := m.requestSave()
	m.openFile(resolveArg(filepath.Join(dir, "b.md")), []byte("# B\n"), deck.MarkdownSegmenter{}, deck.MarkdownSegmenter{}.Segment([]byte("# B\n")))

	m, _ = update(t, m, save())
	if m.saveErr != "" {
		t.Errorf("saveErr = %q on b.md, want it empty: the failure was a.md's", m.saveErr)
	}
	if m.notice == "" {
		t.Error("the old file's failed save wasn't reported at all")
	}
}

// TestP9RequestsForAnEarlierFileAreRefused: a 9P write or /goto checked
// against one file but applied after the buffer switched to another is
// refused instead of landing in the wrong file.
func TestP9RequestsForAnEarlierFileAreRefused(t *testing.T) {
	m, _ := saveTestModel(t, "a.md", "# A\n\nalpha\n")
	gen := m.fileGen
	src := []byte("# B\n\nbeta\n")
	m.openFile(resolveArg("b.md"), src, deck.MarkdownSegmenter{}, deck.MarkdownSegmenter{}.Segment(src))

	result := make(chan error, 1)
	m, _ = update(t, m, p9WriteMsg{gen: gen, cardIdx: 0, content: []byte("# A\n\nfrom a script\n"), result: result})
	if err := <-result; err == nil {
		t.Error("a write meant for a.md was applied to b.md")
	}
	if m.hasUnsavedChanges() {
		t.Error("b.md was edited by a write meant for a.md")
	}

	m.cursor = 0
	m, _ = update(t, m, p9GotoMsg{gen: gen, line: 3, result: result})
	if err := <-result; err == nil || m.editing {
		t.Errorf("a jump meant for a.md was applied to b.md (err %v)", err)
	}

	m, _ = update(t, m, p9WriteMsg{gen: m.fileGen, cardIdx: 0, content: []byte("# B\n\nok\n"), result: result})
	if err := <-result; err != nil {
		t.Errorf("a write for the open file was refused: %v", err)
	}
}

// TestQueuedSaveIsNotAConflict: Ctrl+S pressed while a save is writing
// queues a second save, which must not take the first save's own write
// for another program's change.
func TestQueuedSaveIsNotAConflict(t *testing.T) {
	m, path := saveTestModel(t, "f.md", "# A\n\na\n")
	m.disk = statDisk(m.loc)
	m.setEdited(0, "# A\n\nfirst\n")
	first := m.requestSave()
	m.setEdited(0, "# A\n\nsecond, longer\n")
	if cmd := m.requestSave(); cmd != nil {
		t.Fatal("a second save started while one is writing")
	}
	next := m.applySaveDone(first().(saveDoneMsg))
	if next == nil {
		t.Fatal("the queued save didn't start")
	}
	m.applySaveDone(next().(saveDoneMsg))
	if m.diskConflict {
		t.Fatal("the queued save reported the first save's write as a conflict")
	}
	if got := readString(t, path); got != "# A\n\nsecond, longer\n" {
		t.Errorf("disk = %q, want the later edit", got)
	}
}
