package notes

import (
	"strings"
	"testing"
)

func TestSidecarPath(t *testing.T) {
	if got := SidecarPath("foo.go"); got != "foo.go.9an" {
		t.Errorf("SidecarPath(%q) = %q, want %q", "foo.go", got, "foo.go.9an")
	}
	if got := SidecarPath("parser.py"); got != "parser.py.9an" {
		t.Errorf("SidecarPath(%q) = %q, want %q", "parser.py", got, "parser.py.9an")
	}
}

func TestParse(t *testing.T) {
	src := "# func: func Foo() error\n" +
		"Why this exists...\n" +
		"\n" +
		"# type: type Bar struct\n" +
		"Invariant: never nil.\n"

	s := Parse([]byte(src))
	if got := s.Len(); got != 2 {
		t.Fatalf("Len() = %d, want 2", got)
	}
	if body, ok := s.Get("func", "func Foo() error"); !ok || body != "Why this exists..." {
		t.Errorf("Get(func, ...) = %q, %v, want %q, true", body, ok, "Why this exists...")
	}
	if body, ok := s.Get("type", "type Bar struct"); !ok || body != "Invariant: never nil." {
		t.Errorf("Get(type, ...) = %q, %v, want %q, true", body, ok, "Invariant: never nil.")
	}
	if _, ok := s.Get("func", "no such title"); ok {
		t.Error("Get for a missing card should report ok=false")
	}
}

func TestParseEmpty(t *testing.T) {
	if got := Parse(nil).Len(); got != 0 {
		t.Errorf("Parse(nil).Len() = %d, want 0", got)
	}
	if got := Parse([]byte("")).Len(); got != 0 {
		t.Errorf("Parse(\"\").Len() = %d, want 0", got)
	}
}

func TestParseIgnoresContentBeforeFirstHeading(t *testing.T) {
	src := "some stray preamble text\nmore of it\n\n# func: Foo\nnote body\n"
	s := Parse([]byte(src))
	if got := s.Len(); got != 1 {
		t.Fatalf("Len() = %d, want 1", got)
	}
	if body, ok := s.Get("func", "Foo"); !ok || body != "note body" {
		t.Errorf("Get(func, Foo) = %q, %v, want %q, true", body, ok, "note body")
	}
}

func TestParseEmptyTitle(t *testing.T) {
	src := "# heading: \nbody for a bare heading\n"
	s := Parse([]byte(src))
	if body, ok := s.Get("heading", ""); !ok || body != "body for a bare heading" {
		t.Errorf("Get(heading, \"\") = %q, %v, want %q, true", body, ok, "body for a bare heading")
	}
}

func TestParsePreservesInternalBlankLinesButTrimsEdges(t *testing.T) {
	src := "# func: Foo\n" +
		"\n" +
		"first paragraph\n" +
		"\n" +
		"second paragraph\n" +
		"\n" +
		"\n"
	s := Parse([]byte(src))
	want := "first paragraph\n\nsecond paragraph"
	if body, _ := s.Get("func", "Foo"); body != want {
		t.Errorf("Get(func, Foo) = %q, want %q", body, want)
	}
}

func TestSetUpdatesInPlacePreservingOrder(t *testing.T) {
	s := New()
	s.Set("func", "A", "note A")
	s.Set("func", "B", "note B")
	s.Set("func", "A", "note A, revised")

	got := string(s.Marshal())
	want := "# func: A\nnote A, revised\n\n# func: B\nnote B\n"
	if got != want {
		t.Errorf("Marshal() =\n%q\nwant\n%q", got, want)
	}
}

func TestDelete(t *testing.T) {
	s := New()
	s.Set("func", "A", "note A")
	s.Set("func", "B", "note B")
	s.Set("func", "C", "note C")

	if !s.Delete("func", "B") {
		t.Fatal("Delete(func, B) = false, want true")
	}
	if s.Delete("func", "B") {
		t.Error("Delete(func, B) a second time = true, want false")
	}
	if s.Len() != 2 {
		t.Fatalf("Len() = %d, want 2", s.Len())
	}
	// Order and indexing after a mid-list delete must both still work.
	if body, ok := s.Get("func", "C"); !ok || body != "note C" {
		t.Errorf("Get(func, C) after deleting B = %q, %v, want %q, true", body, ok, "note C")
	}
	want := "# func: A\nnote A\n\n# func: C\nnote C\n"
	if got := string(s.Marshal()); got != want {
		t.Errorf("Marshal() =\n%q\nwant\n%q", got, want)
	}
}

func TestRoundTrip(t *testing.T) {
	src := "# func: func Foo() error\n" +
		"Why this exists...\n" +
		"\n" +
		"# type: type Bar struct\n" +
		"Invariant: never nil.\n"

	s := Parse([]byte(src))
	if got := string(s.Marshal()); got != src {
		t.Errorf("round trip mismatch:\ngot:\n%q\nwant:\n%q", got, src)
	}
}

func TestNilSidecarIsSafeToRead(t *testing.T) {
	var s *Sidecar
	if got := s.Len(); got != 0 {
		t.Errorf("nil.Len() = %d, want 0", got)
	}
	if body, ok := s.Get("func", "Foo"); ok || body != "" {
		t.Errorf("nil.Get(func, Foo) = %q, %v, want \"\", false", body, ok)
	}
	if got := s.Marshal(); len(got) != 0 {
		t.Errorf("nil.Marshal() = %q, want nothing", got)
	}
}

func TestMarshalEmptySidecar(t *testing.T) {
	if got := string(New().Marshal()); got != "" {
		t.Errorf("Marshal() on an empty Sidecar = %q, want \"\"", got)
	}
}

func TestToggleFlagOnAndOff(t *testing.T) {
	s := New()
	if s.HasFlag("func", "Foo", "todo") {
		t.Fatal("HasFlag should start false")
	}
	s.ToggleFlag("func", "Foo", "todo")
	if !s.HasFlag("func", "Foo", "todo") {
		t.Error("expected HasFlag(todo) = true after toggling on")
	}
	s.ToggleFlag("func", "Foo", "todo")
	if s.HasFlag("func", "Foo", "todo") {
		t.Error("expected HasFlag(todo) = false after toggling back off")
	}
}

func TestToggleFlagCreatesABodylessEntry(t *testing.T) {
	s := New()
	s.ToggleFlag("func", "Foo", "todo")
	if s.Len() != 1 {
		t.Fatalf("Len() = %d, want 1", s.Len())
	}
	if body, ok := s.Get("func", "Foo"); !ok || body != "" {
		t.Errorf("Get(func, Foo) = %q, %v, want \"\", true", body, ok)
	}
}

func TestToggleFlagRemovesAnEntryLeftWithNoBodyAndNoFlags(t *testing.T) {
	s := New()
	s.ToggleFlag("func", "Foo", "todo")
	s.ToggleFlag("func", "Foo", "todo") // back off — body was always empty
	if s.Len() != 0 {
		t.Errorf("Len() = %d, want 0 (entry should be gone, not left empty)", s.Len())
	}
}

func TestToggleFlagKeepsAnEntryThatStillHasANote(t *testing.T) {
	s := New()
	s.Set("func", "Foo", "some note text")
	s.ToggleFlag("func", "Foo", "todo")
	s.ToggleFlag("func", "Foo", "todo") // flag off, but body remains
	if body, ok := s.Get("func", "Foo"); !ok || body != "some note text" {
		t.Errorf("Get(func, Foo) = %q, %v, want %q, true", body, ok, "some note text")
	}
}

func TestSetPreservesExistingFlags(t *testing.T) {
	s := New()
	s.ToggleFlag("func", "Foo", "todo")
	s.Set("func", "Foo", "now with a note")
	if !s.HasFlag("func", "Foo", "todo") {
		t.Error("expected the flag to survive a Set() body update")
	}
}

func TestAnnotated(t *testing.T) {
	s := New()
	if s.Annotated("func", "Foo") {
		t.Error("nothing recorded yet — Annotated should be false")
	}
	s.ToggleFlag("func", "Foo", "todo")
	if !s.Annotated("func", "Foo") {
		t.Error("a flag alone should count as Annotated")
	}
	s.ToggleFlag("func", "Foo", "todo")
	if s.Annotated("func", "Foo") {
		t.Error("no flag and no body left — Annotated should be false again")
	}
	s.Set("func", "Bar", "a note")
	if !s.Annotated("func", "Bar") {
		t.Error("a non-empty body alone should count as Annotated")
	}
}

func TestAnnotatedAndHasFlagOnNilSidecar(t *testing.T) {
	var s *Sidecar
	if s.Annotated("func", "Foo") {
		t.Error("nil.Annotated should be false")
	}
	if s.HasFlag("func", "Foo", "todo") {
		t.Error("nil.HasFlag should be false")
	}
}

func TestParseFlagsLine(t *testing.T) {
	src := "# func: Foo\n" +
		"flags: todo, needs-review\n" +
		"the note body\n"
	s := Parse([]byte(src))
	if !s.HasFlag("func", "Foo", "todo") || !s.HasFlag("func", "Foo", "needs-review") {
		t.Error("expected both todo and needs-review to be set")
	}
	if body, _ := s.Get("func", "Foo"); body != "the note body" {
		t.Errorf("body = %q, want %q (the flags line must not become part of it)", body, "the note body")
	}
}

func TestParseFlaglessEntryStillWorks(t *testing.T) {
	// A sidecar written before flags existed — no "flags:" line at all.
	src := "# func: Foo\nplain body, no flags line\n"
	s := Parse([]byte(src))
	if s.HasFlag("func", "Foo", "todo") {
		t.Error("expected no flags")
	}
	if body, _ := s.Get("func", "Foo"); body != "plain body, no flags line" {
		t.Errorf("body = %q, want the whole first line kept", body)
	}
}

func TestParseFlaglessEntryWithNoBodyAtAll(t *testing.T) {
	// A card with only a flag, no note text — the flags line is
	// immediately followed by the next heading or EOF.
	src := "# func: Foo\nflags: todo\n"
	s := Parse([]byte(src))
	if !s.HasFlag("func", "Foo", "todo") {
		t.Error("expected todo to be set")
	}
	if body, ok := s.Get("func", "Foo"); !ok || body != "" {
		t.Errorf("Get(func, Foo) = %q, %v, want \"\", true", body, ok)
	}
}

func TestMarshalFlagsAreSortedForDeterminism(t *testing.T) {
	s := New()
	s.ToggleFlag("func", "Foo", "needs-review")
	s.ToggleFlag("func", "Foo", "todo")
	want := "# func: Foo\nflags: needs-review, todo\n"
	if got := string(s.Marshal()); got != want {
		t.Errorf("Marshal() = %q, want %q", got, want)
	}
}

func TestFlagsRoundTrip(t *testing.T) {
	src := "# func: Foo\n" +
		"flags: needs-review, todo\n" +
		"a note too\n" +
		"\n" +
		"# func: Bar\n" +
		"flags: todo\n"
	s := Parse([]byte(src))
	if got := string(s.Marshal()); got != src {
		t.Errorf("round trip mismatch:\ngot:\n%q\nwant:\n%q", got, src)
	}
}

// TestKindForSeparatesDuplicateTitles: two cards with the same kind and
// title get separate notes, and both survive a round trip to disk.
func TestKindForSeparatesDuplicateTitles(t *testing.T) {
	if got := KindFor("func", 1); got != "func" {
		t.Errorf("KindFor(func, 1) = %q, want the bare kind", got)
	}
	s := New()
	s.Set(KindFor("func", 1), "func init() {", "first")
	s.Set(KindFor("func", 2), "func init() {", "second")

	back := Parse(s.Marshal())
	for n, want := range map[int]string{1: "first", 2: "second"} {
		if body, ok := back.Get(KindFor("func", n), "func init() {"); !ok || body != want {
			t.Errorf("occurrence %d after a round trip = %q, %v; want %q", n, body, ok, want)
		}
	}
	if !strings.Contains(string(s.Marshal()), "# func#2: func init() {\n") {
		t.Errorf("Marshal() = %q, want a \"# func#2: ...\" heading", s.Marshal())
	}
}

func TestEntriesAndMove(t *testing.T) {
	s := Parse([]byte("# func: Old()\nflags: todo\nthe note\n\n# func: Other()\nother\n"))
	got := s.Entries()
	if len(got) != 2 || got[0].Title != "Old()" || got[0].Body != "the note" || len(got[0].Flags) != 1 {
		t.Fatalf("Entries = %+v", got)
	}

	if err := s.Move("func", "Old()", "func", "Other()"); err == nil {
		t.Error("Move onto a card with its own note succeeded")
	}
	if err := s.Move("func", "Gone()", "func", "New()"); err == nil {
		t.Error("Move of a missing note succeeded")
	}
	if err := s.Move("func", "Old()", "func", "New()"); err != nil {
		t.Fatalf("Move: %v", err)
	}
	if _, ok := s.Get("func", "Old()"); ok {
		t.Error("the old key still has the note")
	}
	if body, _ := s.Get("func", "New()"); body != "the note" || !s.HasFlag("func", "New()", "todo") {
		t.Errorf("new key: body %q, todo %v; want the note and its flag", body, s.HasFlag("func", "New()", "todo"))
	}
	if want := "# func: New()\nflags: todo\nthe note\n\n# func: Other()\nother\n"; string(s.Marshal()) != want {
		t.Errorf("Marshal = %q, want the note in its old place", s.Marshal())
	}
	// An empty entry left on the target (an emptied note) doesn't block
	// the move, and moving onto itself is a no-op.
	s.Set("func", "Empty()", "")
	if err := s.Move("func", "Other()", "func", "Empty()"); err != nil {
		t.Fatalf("Move onto an empty entry: %v", err)
	}
	if body, _ := s.Get("func", "Empty()"); body != "other" || s.Len() != 2 {
		t.Errorf("after moving onto an empty entry: body %q, %d notes", body, s.Len())
	}
	if err := s.Move("func", "Empty()", "func", "Empty()"); err != nil {
		t.Errorf("Move onto itself: %v", err)
	}
	var nilSidecar *Sidecar
	if nilSidecar.Entries() != nil {
		t.Error("nil.Entries() != nil")
	}
}
