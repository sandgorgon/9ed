package main

import (
	"strings"
	"testing"

	"github.com/sandgorgon/tui/input"
	"github.com/sandgorgon/tui/tui"

	"github.com/sandgorgon/9ed/deck"
	"github.com/sandgorgon/9ed/notes"
)

// docTestModel is a Go file of three cards — a one-line preamble, a
// ten-line func, and a short func — in a 40x8 terminal: 7 document
// rows above the status bar, fewer than the long func needs.
func docTestModel() *model {
	var b strings.Builder
	b.WriteString("package foo\n\n")
	b.WriteString("func Long() {\n")
	for i := range 8 {
		b.WriteString("\tx" + string(rune('a'+i)) + " := 1\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("func Short() {}\n")
	src := []byte(b.String())
	seg := deck.GoSegmenter{}
	return &model{path: "f.go", src: src, seg: seg, cards: seg.Segment(src), notesFile: notes.New(), view: &bufferView{}, width: 40, height: 8}
}

func docSend(t *testing.T, m *model, msgs ...tui.Msg) *model {
	t.Helper()
	for _, msg := range msgs {
		mm, _ := m.Update(msg)
		m = mm.(*model)
	}
	return m
}

func TestDocLayout(t *testing.T) {
	m := docTestModel()
	if len(m.cards) != 3 {
		t.Fatalf("got %d cards, want 3: %+v", len(m.cards), m.cards)
	}
	l := m.docLayout()
	for i, h := range l.headers {
		if r := l.rows[h]; !r.header || r.card != i {
			t.Errorf("headers[%d] = row %d = %+v, want card %d's header", i, h, r, i)
		}
	}
	if got := l.firstLines[2]; got != cardFirstLine(m.src, m.cards[2].Span[0]) {
		t.Errorf("firstLines[2] = %d, want %d", got, cardFirstLine(m.src, m.cards[2].Span[0]))
	}
	// Every body line appears exactly once, unwrapped (soft wrap off).
	bodyRows := 0
	for _, r := range l.rows {
		if !r.header {
			bodyRows++
		}
	}
	want := 0
	for i := range m.cards {
		want += len(bodyLines(m.cardBody(i)))
	}
	if bodyRows != want {
		t.Errorf("%d body rows, want %d", bodyRows, want)
	}
}

func TestWrapDocLine(t *testing.T) {
	cases := []struct {
		line  string
		width int
		want  []string
	}{
		{"", 10, []string{""}},
		{"short", 10, []string{"short"}},
		{"one two three", 8, []string{"one two ", "three"}},
		{"abcdefghij", 4, []string{"abcd", "efgh", "ij"}},
		{"日本語です", 4, []string{"日本", "語で", "す"}},
		{"ab\tcd ef", 6, []string{"ab\t", "cd ef"}},
	}
	for _, c := range cases {
		line := []rune(c.line)
		var got []string
		for _, s := range wrapDocLine(line, c.width) {
			got = append(got, string(line[s[0]:s[1]]))
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("wrapDocLine(%q, %d) = %q, want %q", c.line, c.width, got, c.want)
		}
	}
}

func TestDocViewRendersBodies(t *testing.T) {
	m := docTestModel()
	screen := tui.NewApp(m, 40, 8).Buffer().String()
	for _, want := range []string{"> ", "package foo", "func Long() {"} {
		if !strings.Contains(screen, want) {
			t.Errorf("missing %q in:\n%s", want, screen)
		}
	}
	if got := m.navStatusText(false); !strings.Contains(got, "v: outline") {
		t.Errorf("status line should offer the outline, got %q", got)
	}

	m.outline = true
	screen = tui.NewApp(m, 40, 8).Buffer().String()
	if strings.Contains(screen, "xa := 1") {
		t.Errorf("outline should show titles only, got:\n%s", screen)
	}
}

func TestDocNavigation(t *testing.T) {
	t.Run("j snaps the next card's header to the top", func(t *testing.T) {
		m := docSend(t, docTestModel(), navDown)
		l := m.docLayout()
		if m.cursor != 1 || m.docTop != l.headers[1] {
			t.Errorf("cursor = %d, docTop = %d; want 1, %d", m.cursor, m.docTop, l.headers[1])
		}
	})

	t.Run("the last card's snap is clamped to the last screenful", func(t *testing.T) {
		m := docSend(t, docTestModel(), navLast)
		l := m.docLayout()
		if want := len(l.rows) - m.docViewH(); m.cursor != 2 || m.docTop != want {
			t.Errorf("cursor = %d, docTop = %d; want 2, %d", m.cursor, m.docTop, want)
		}
	})

	t.Run("PgDn scrolls a screenful and the top row's card becomes current", func(t *testing.T) {
		m := docTestModel()
		l := m.docLayout()
		m = docSend(t, m, navPageDown)
		if m.docTop != m.docViewH() {
			t.Fatalf("docTop = %d, want %d", m.docTop, m.docViewH())
		}
		if want := l.rows[m.docTop].card; m.cursor != want {
			t.Errorf("cursor = %d, want %d (the card on the top row)", m.cursor, want)
		}
		m = docSend(t, m, navPageUp)
		if m.docTop != 0 || m.cursor != 0 {
			t.Errorf("after PgUp: docTop = %d, cursor = %d; want 0, 0", m.docTop, m.cursor)
		}
	})

	t.Run("k mid-card goes back to that card's header first", func(t *testing.T) {
		m := docSend(t, docTestModel(), navDown, docScrollMsg{delta: 2})
		l := m.docLayout()
		if m.cursor != 1 || m.docTop != l.headers[1]+2 {
			t.Fatalf("setup: cursor = %d, docTop = %d", m.cursor, m.docTop)
		}
		m = docSend(t, m, navUp)
		if m.cursor != 1 || m.docTop != l.headers[1] {
			t.Errorf("first k: cursor = %d, docTop = %d; want 1, %d", m.cursor, m.docTop, l.headers[1])
		}
		m = docSend(t, m, navUp)
		if m.cursor != 0 || m.docTop != 0 {
			t.Errorf("second k: cursor = %d, docTop = %d; want 0, 0", m.cursor, m.docTop)
		}
	})

	t.Run("the wheel scrolls and clicks open the clicked card", func(t *testing.T) {
		m := docTestModel()
		if msg := m.docEvent(input.MouseEvent{Button: input.MouseWheelDown}); msg != (docScrollMsg{delta: docWheelStep}) {
			t.Errorf("wheel down = %#v", msg)
		}
		if msg := m.docEvent(input.MouseEvent{Button: input.MouseLeft, Y: 2}); msg != (clickCardMsg{idx: 2}) {
			t.Errorf("click = %#v", msg)
		}
		w := &docWidget{docProps{rows: []docPaintRow{{card: 0}, {card: 1}}, onEvent: m.docEvent}}
		cmd := w.HandleEvent(input.MouseEvent{Button: input.MouseLeft, Y: 1})
		if cmd == nil || cmd() != (clickCardMsg{idx: 1}) {
			t.Error("a click on screen row 1 should open that row's card")
		}
	})

	t.Run("v toggles the outline and back, landing on the current card", func(t *testing.T) {
		m := docSend(t, docTestModel(), input.KeyEvent{Rune: 'v'})
		if !m.outline {
			t.Fatal("v: want the outline")
		}
		m = docSend(t, m, navDown, navDown, input.KeyEvent{Rune: 'v'})
		l := m.docLayout()
		if m.outline || m.cursor != 2 || m.docTop != m.clampDocTop(l, l.headers[2]) {
			t.Errorf("outline = %v, cursor = %d, docTop = %d", m.outline, m.cursor, m.docTop)
		}
	})

	t.Run("in the outline, PgDn still moves by cards", func(t *testing.T) {
		m := docTestModel()
		m.outline = true
		m = docSend(t, m, navPageDown)
		if m.cursor != 2 || m.docTop != 0 {
			t.Errorf("cursor = %d, docTop = %d; want 2, 0", m.cursor, m.docTop)
		}
	})
}

func TestDocViewPinsHeaderMidCard(t *testing.T) {
	m := docSend(t, docTestModel(), navDown, docScrollMsg{delta: 3})
	screen := tui.NewApp(m, 40, 8).Buffer().String()
	first, _, _ := strings.Cut(screen, "\n")
	if !strings.HasPrefix(first, "> ") || !strings.Contains(first, "func Long()") {
		t.Errorf("first row should be the current card's pinned header, got:\n%s", screen)
	}
	if !strings.Contains(screen, "xc := 1") {
		t.Errorf("the top body row should still show below the header, got:\n%s", screen)
	}
}

func TestDocViewExpandsTabs(t *testing.T) {
	m := docTestModel()
	screen := tui.NewApp(m, 40, 8).Buffer().String()
	if !strings.Contains(screen, "     xa := 1") { // gutter "4 " minus its space, then 4 columns of tab
		t.Errorf("want the tab expanded to the next tab stop, got:\n%s", screen)
	}
	if got := docCols('\t', 1); got != 3 {
		t.Errorf("docCols(tab, 1) = %d, want 3", got)
	}
}
