package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sandgorgon/9ed/deck"
)

func TestReassembleRoundTrip(t *testing.T) {
	src := []byte("package foo\n\nvar A = 1\n\nvar B = 2\n")
	m := newModel("f.go", src, deck.GoSegmenter{}, deck.GoSegmenter{}.Segment(src), nil, nil)

	if got := string(m.reassemble()); got != string(src) {
		t.Fatalf("unedited reassemble = %q, want %q", got, src)
	}
}

// TestReassembleInsertsMissingNewline is a regression test for a bug
// caught interactively (M4, tmux verification): editing a card so its
// new content no longer ends in '\n' silently glued the next card's
// first line onto it once reassembled, changing that next card's
// meaning entirely (a var declaration swallowed into a comment). See
// reassemble's comment for the fix.
func TestReassembleInsertsMissingNewline(t *testing.T) {
	src := []byte("package foo\n\nvar A = 1\n\nvar B = 2\n")
	cards := deck.GoSegmenter{}.Segment(src)
	m := newModel("f.go", src, deck.GoSegmenter{}, cards, nil, nil)

	// Find the "var A" card and edit it to drop its trailing newline —
	// exactly what typing into TextArea without pressing Enter produces.
	idx := -1
	for i, c := range cards {
		if strings.Contains(c.Title, "var A") {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatalf("no card titled \"var A\" in %+v", cards)
	}
	edited := strings.TrimSuffix(m.cardBody(idx), "\n")
	m.setEdited(idx, edited)

	got := m.reassemble()
	if !strings.Contains(string(got), "\nvar B = 2\n") {
		t.Fatalf("reassemble() = %q — \"var B\" got glued onto the previous line instead of staying on its own", got)
	}

	// The result should also still segment back into the same shape:
	// "var B" must survive as its own card, not vanish into a comment.
	newCards := deck.GoSegmenter{}.Segment(got)
	found := false
	for _, c := range newCards {
		if strings.Contains(c.Title, "var B") {
			found = true
		}
	}
	if !found {
		t.Fatalf("re-segmenting reassemble()'s output lost the \"var B\" card entirely: %+v", newCards)
	}
}

// TestReassembleInsertedCard is the concrete scenario insertCard (M9)
// exists for: a new function typed into a card inserted between two
// existing ones reassembles correctly and re-segments into three real
// decls, the new one landing in between, not swallowed by either
// neighbor.
func TestReassembleInsertedCard(t *testing.T) {
	src := []byte("package foo\n\nfunc A() {}\n\nfunc B() {}\n")
	cards := deck.GoSegmenter{}.Segment(src) // [0]=preamble, [1]=A, [2]=B
	m := newModel("f.go", src, deck.GoSegmenter{}, cards, nil, nil)

	m.insertCard(2, cards[1].Span[1]) // between A and B, matching insertBelow on A
	m.setEdited(2, "func New() {}\n")

	got := m.reassemble()
	newCards := deck.GoSegmenter{}.Segment(got)
	if len(newCards) != 4 {
		t.Fatalf("re-segmented into %d cards, want 4 (preamble, A, New, B): %+v", len(newCards), newCards)
	}
	if !strings.Contains(newCards[1].Title, "func A") || !strings.Contains(newCards[2].Title, "func New") || !strings.Contains(newCards[3].Title, "func B") {
		t.Fatalf("cards out of order or wrong: %+v", newCards)
	}
}

// TestAtomicWriteOSFollowsSymlink: saving through a symlink must write
// the file the link points to and leave the link itself in place.
// Renaming the temp file over the link's own path used to replace the
// link with a regular file, leaving the real file unchanged.
func TestAtomicWriteOSFollowsSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "sub", "real.txt")
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Two hops, the first relative, so both kinds of link are followed.
	mid := filepath.Join(dir, "mid.txt")
	if err := os.Symlink(real, mid); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink("mid.txt", link); err != nil {
		t.Fatal(err)
	}

	if err := atomicWriteOS(link, []byte("new\n")); err != nil {
		t.Fatalf("atomicWriteOS: %v", err)
	}
	for _, l := range []string{link, mid} {
		if fi, err := os.Lstat(l); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s is no longer a symlink (err %v)", filepath.Base(l), err)
		}
	}
	if got, _ := os.ReadFile(real); string(got) != "new\n" {
		t.Errorf("real file = %q, want %q", got, "new\n")
	}
	if fi, _ := os.Stat(real); fi.Mode().Perm() != 0o600 {
		t.Errorf("real file mode = %v, want 0600 kept", fi.Mode().Perm())
	}
}

// TestAtomicWriteOSDanglingSymlink: a link whose target doesn't exist
// yet creates the target, like any editor's "open to create" through a
// link, rather than replacing the link.
func TestAtomicWriteOSDanglingSymlink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink("target.txt", link); err != nil {
		t.Fatal(err)
	}
	if err := atomicWriteOS(link, []byte("hi\n")); err != nil {
		t.Fatalf("atomicWriteOS: %v", err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("link replaced (err %v)", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "target.txt")); string(got) != "hi\n" {
		t.Errorf("target = %q, want %q", got, "hi\n")
	}
}
