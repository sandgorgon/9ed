package main

import (
	"strings"
	"testing"

	"github.com/sandgorgon/tui/input"
	"github.com/sandgorgon/tui/style"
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
	for i, st := range l.starts {
		if r := l.rows[st]; r.card != i || r.line != 0 || r.cont {
			t.Errorf("starts[%d] = row %d = %+v, want card %d's first line", i, st, r, i)
		}
		if l.ends[i] <= st || l.rows[l.ends[i]-1].card != i || (l.ends[i] < len(l.rows) && l.rows[l.ends[i]].card == i) {
			t.Errorf("ends[%d] = %d doesn't end card %d", i, l.ends[i], i)
		}
	}
	if got := l.firstLines[2]; got != cardFirstLine(m.src, m.cards[2].Span[0]) {
		t.Errorf("firstLines[2] = %d, want %d", got, cardFirstLine(m.src, m.cards[2].Span[0]))
	}
	// Every body line appears exactly once, unwrapped (soft wrap off),
	// and there are no other rows.
	bodyRows := len(l.rows)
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
	for _, want := range []string{"╺ package foo", "┌ func Long() {"} {
		if !strings.Contains(screen, want) {
			t.Errorf("missing %q in:\n%s", want, screen)
		}
	}
	if got := m.navStatusText(false); !strings.Contains(got, "v: outline") {
		t.Errorf("status line should offer the outline, got %q", got)
	}
	if strings.Contains(screen, "> ") {
		t.Errorf("no header rows, so no > marker, got:\n%s", screen)
	}

	m.outline = true
	screen = tui.NewApp(m, 40, 8).Buffer().String()
	if strings.Contains(screen, "xa := 1") {
		t.Errorf("outline should show titles only, got:\n%s", screen)
	}
}

func TestDocNavigation(t *testing.T) {
	t.Run("j snaps the next card's first line to the top", func(t *testing.T) {
		m := docSend(t, docTestModel(), navDown)
		l := m.docLayout()
		if m.cursor != 1 || m.docTop != l.starts[1] {
			t.Errorf("cursor = %d, docTop = %d; want 1, %d", m.cursor, m.docTop, l.starts[1])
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

	t.Run("k mid-card goes back to that card's first line first", func(t *testing.T) {
		m := docSend(t, docTestModel(), navDown, docScrollMsg{delta: 2})
		l := m.docLayout()
		if m.cursor != 1 || m.docTop != l.starts[1]+2 {
			t.Fatalf("setup: cursor = %d, docTop = %d", m.cursor, m.docTop)
		}
		m = docSend(t, m, navUp)
		if m.cursor != 1 || m.docTop != l.starts[1] {
			t.Errorf("first k: cursor = %d, docTop = %d; want 1, %d", m.cursor, m.docTop, l.starts[1])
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
		if m.outline || m.cursor != 2 || m.docTop != m.clampDocTop(l, l.starts[2]) {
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

// Scrolled into the middle of a card, the status line still says which
// card is current, now that no header row is pinned above it.
func TestDocViewNamesTheCurrentCardMidCard(t *testing.T) {
	m := docSend(t, docTestModel(), navDown, docScrollMsg{delta: 3})
	screen := tui.NewApp(m, 40, 8).Buffer().String()
	first, _, _ := strings.Cut(screen, "\n")
	if !strings.Contains(first, "┃") || !strings.Contains(first, "xc := 1") {
		t.Errorf("the top row should be the current card's body, got:\n%s", screen)
	}
	if got := m.navStatusText(false); !strings.Contains(got, "func Long() {") || strings.Contains(got, "func func") {
		t.Errorf("status line should name the current card once, got %q", got)
	}
	m.cursor = 0
	if got := m.navStatusText(false); !strings.Contains(got, "preamble package foo") {
		t.Errorf("a kind the title doesn't start with is named, got %q", got)
	}
}

// docTestRows lays out m and paints each row's runs as plain text.
func docTestRows(m *model) (docLayout, []string) {
	l := m.docLayout()
	var rows []string
	for k := range l.rows {
		var b strings.Builder
		for _, run := range m.docBodyRow(l, k, []rune(m.cardBody(l.rows[k].card)), nil).runs {
			b.WriteString(run.text)
		}
		rows = append(rows, b.String())
	}
	return l, rows
}

func TestDocBrackets(t *testing.T) {
	m := docTestModel() // cursor on card 0, the one-line preamble
	l, rows := docTestRows(m)
	brackets := ""
	for _, r := range rows {
		brackets += string([]rune(r)[l.gutterW])
	}
	// package foo and a blank line, func Long (10 lines) and a blank
	// line, func Short: the blank lines ending a card get no bracket.
	want := "╺" + " " + "┌" + strings.Repeat("│", 8) + "└" + " " + "╶"
	if brackets != want {
		t.Errorf("brackets = %s, want %s", brackets, want)
	}
	if len(l.rows) != 14 {
		t.Errorf("%d rows, want 14 (no headers)", len(l.rows))
	}

	m.cursor = 1
	_, rows = docTestRows(m)
	if !strings.Contains(rows[2], "┏ func Long() {") || !strings.Contains(rows[11], "┗ }") || !strings.Contains(rows[0], "╶ package foo") {
		t.Errorf("the current card's bracket should be heavy, others light:\n%s", strings.Join(rows, "\n"))
	}
}

func TestDocCurrentCardBackground(t *testing.T) {
	m := docTestModel()
	m.theme = style.DefaultDark()
	m.cursor = 1
	l := m.docLayout()
	for k, r := range l.rows {
		row := m.docBodyRow(l, k, []rune(m.cardBody(r.card)), nil)
		if (r.card == 1) != (row.fill != nil) {
			t.Errorf("row %d (card %d): fill = %v; only the current card has a background", k, r.card, row.fill)
		}
		if row.fill != nil && row.fill.Bg != currentCardBg(m.theme) {
			t.Errorf("row %d: background %v, want %v", k, row.fill.Bg, currentCardBg(m.theme))
		}
	}
	if currentCardBg(style.DefaultLight()) == currentCardBg(style.DefaultDark()) {
		t.Error("light and dark themes should lift the background in opposite directions")
	}
}

func TestDocBracketColorShowsUnsavedChanges(t *testing.T) {
	m := docTestModel()
	m.theme = style.DefaultDark()
	bg := m.theme.Text()
	if got := m.docBracketStyle(2, bg).Fg; got != m.theme.Border {
		t.Errorf("an unchanged card's bracket = %v, want the border color %v", got, m.theme.Border)
	}
	if got := m.docBracketStyle(m.cursor, bg).Fg; got != m.theme.Muted {
		t.Errorf("the unchanged current card's bracket = %v, want the stronger muted gray %v", got, m.theme.Muted)
	}
	m.noteEdited = map[int]bool{2: true}
	if got := m.docBracketStyle(2, bg).Fg; got != m.theme.Primary {
		t.Errorf("a changed card's bracket = %v, want the primary color %v", got, m.theme.Primary)
	}
	if hints := m.docHints(2, bg, false); len(hints) == 0 || hints[0].text != dirtyGlyph {
		t.Errorf("a changed card's hints should start with %s, got %+v", dirtyGlyph, hints)
	}
}

func TestDocHints(t *testing.T) {
	m := docTestModel()
	m.theme = style.DefaultDark()
	m.notesFile.ToggleFlag(m.noteKind(1), m.cards[1].Title, flagNeedsReview)
	_, rows := docTestRows(m)
	if !strings.HasSuffix(rows[2], "func  "+needsReviewGlyph) {
		t.Errorf("card 1's first row should end with its kind and badge, got %q", rows[2])
	}
	if displayWidth(rows[2]) != m.width {
		t.Errorf("hints should be right-aligned to the width %d, row is %d wide: %q", m.width, displayWidth(rows[2]), rows[2])
	}
	if strings.Contains(rows[3], needsReviewGlyph) || strings.Contains(rows[3], "func") {
		t.Errorf("hints belong on the first row only, got %q", rows[3])
	}
	for _, run := range m.docHints(1, m.theme.Text(), false) {
		if run.text == needsReviewGlyph && run.style.Fg != m.theme.Warning {
			t.Errorf("%s should be in the warning color, got %v", needsReviewGlyph, run.style.Fg)
		}
	}

	// Too narrow for the kind: the badge alone; too narrow for that:
	// nothing, and the text is never cut for them.
	m.width = 3 + docBracketW + len("func Long() {") + 2 + 1
	_, rows = docTestRows(m)
	if !strings.HasSuffix(rows[2], "func Long() {  "+needsReviewGlyph) {
		t.Errorf("narrow: want just the badge, got %q", rows[2])
	}
	m.width = 3 + docBracketW + len("func Long() {")
	_, rows = docTestRows(m)
	if !strings.HasSuffix(rows[2], "func Long() {") {
		t.Errorf("too narrow: want no hints, got %q", rows[2])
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
