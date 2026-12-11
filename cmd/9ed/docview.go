// Nav mode's document view: every card shown in full, one after
// another — reading the file the way it's written, rather than the
// outline's one row per card (navView's List, still a 'v' away). There
// are no header rows: a bracket right of the line numbers shows where
// each card starts and ends (┌ │ └, ╶ for one line), heavy (┏ ┃ ┗) on
// the current card, which alone gets a background; the bracket's color
// says whether the card has unsaved changes; and the card's kind and
// badges sit, dimmed, at the right of its first line. The status line
// names the current card. Navigation stays card-granular: j/k move to
// the previous/next card and snap its first line to the top.
// PgUp/PgDn and the mouse wheel scroll freely instead, which is how a
// card taller than the screen gets read; after a scroll the current
// card becomes whichever one owns the top row, so Enter always edits
// what's actually on screen.
//
// The model owns the scroll position (docTop) rather than the widget,
// because which card is current depends on it — the widget only paints
// the rows it's handed and maps clicks back to cards. Search keeps the
// outline: its typeahead filter is a list of matching cards.
package main

import (
	"bytes"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sandgorgon/tui/cell"
	"github.com/sandgorgon/tui/input"
	"github.com/sandgorgon/tui/layout"
	"github.com/sandgorgon/tui/style"
	"github.com/sandgorgon/tui/tui"
	"github.com/sandgorgon/tui/widget"
)

// docWheelStep is how many rows one mouse wheel tick scrolls the
// document view.
const docWheelStep = 3

// docRow is one screen row of the document view: one (wrapped) segment
// of one line of a card's body. A card with an empty body still gets
// one (empty) row, so it can be seen and chosen.
type docRow struct {
	card  int
	line  int  // body rows: 0-based line within the card's body
	start int  // body rows: rune offset into the body where the row begins
	end   int  // body rows: rune offset where it ends, before any '\n'
	cont  bool // a wrapped line's continuation row: blank gutter
}

// docLayout is the whole document laid out as rows. starts[i] is the
// row of card i's first line, and ends[i] one past its last; marks[i]
// one past the last row its bracket marks, which leaves out blank lines
// at the card's end, so cards are set apart by unbracketed blank rows;
// firstLines[i] is its first file line number (for the gutter, matching
// Edit mode's).
type docLayout struct {
	rows       []docRow
	starts     []int
	ends       []int
	marks      []int
	firstLines []int
	gutterW    int
}

// docBracketW is the bracket's width: its glyph and a space.
const docBracketW = 2

// docLayout lays out every card at the current width. With soft wrap
// off, or the width unknown (0, as in tests), each body line is one
// row, cut at the right edge when painted.
func (m *model) docLayout() docLayout {
	l := docLayout{
		starts:     make([]int, len(m.cards)),
		ends:       make([]int, len(m.cards)),
		marks:      make([]int, len(m.cards)),
		firstLines: make([]int, len(m.cards)),
	}
	bodies := make([]string, len(m.cards))
	pos, line, lastLine := 0, 1, 1
	for i, c := range m.cards {
		if c.Span[0] >= pos {
			line += bytes.Count(m.src[pos:c.Span[0]], []byte("\n"))
		} else {
			line = cardFirstLine(m.src, c.Span[0])
		}
		pos = c.Span[0]
		l.firstLines[i] = line
		bodies[i] = m.cardBody(i)
		lastLine = max(lastLine, line+len(bodyLines(bodies[i]))-1)
	}
	l.gutterW = len(strconv.Itoa(lastLine)) + 1

	textW := 0 // 0: don't wrap
	if m.softWrap && m.width > 0 {
		textW = max(m.width-l.gutterW-docBracketW, 1)
	}
	for i, body := range bodies {
		l.starts[i] = len(l.rows)
		if body == "" {
			l.rows = append(l.rows, docRow{card: i})
		}
		off := 0
		l.marks[i] = len(l.rows) + 1
		for n, text := range bodyLines(body) {
			segs := [][2]int{{0, utf8.RuneCountInString(text)}}
			if textW > 0 {
				segs = wrapDocLine([]rune(text), textW)
			}
			for k, s := range segs {
				l.rows = append(l.rows, docRow{card: i, line: n, start: off + s[0], end: off + s[1], cont: k > 0})
			}
			if strings.TrimSpace(text) != "" {
				l.marks[i] = len(l.rows)
			}
			off += utf8.RuneCountInString(text) + 1 // + the '\n'
		}
		l.ends[i] = len(l.rows)
	}
	return l
}

// bodyLines splits a card body into its lines, without the empty
// "line" after a trailing newline; an empty body has none.
func bodyLines(body string) []string {
	if body == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(body, "\n"), "\n")
}

// wrapDocLine breaks line into [start, end) rune segments no wider than
// width columns, after the last space or tab that fits where there is
// one, mid-word otherwise. An empty line is one empty segment.
func wrapDocLine(line []rune, width int) [][2]int {
	var segs [][2]int
	start, col, brk := 0, 0, -1
	for i, r := range line {
		w := docCols(r, col)
		if col+w > width && i > start {
			cut := i
			if brk > start {
				cut = brk
			}
			segs = append(segs, [2]int{start, cut})
			start, brk, col = cut, -1, 0
			for _, rr := range line[start:i] {
				col += docCols(rr, col)
			}
			w = docCols(r, col)
		}
		col += w
		if r == ' ' || r == '\t' {
			brk = i + 1
		}
	}
	return append(segs, [2]int{start, len(line)})
}

// docTabWidth is the tab stop interval everywhere 9ed shows text: the
// document view, and Edit/Note mode's TextArea (its TabWidth), so a
// card's indentation doesn't shift on opening it.
const docTabWidth = 4

// docCols is how many columns r takes when it starts at column col of
// a row: a tab reaches the next tab stop; anything else is its width as
// tui paints it (see displayWidth), control runes taking one column.
func docCols(r rune, col int) int {
	switch {
	case r == '\t':
		return docTabWidth - col%docTabWidth
	case r < utf8.RuneSelf:
		return 1
	}
	return displayWidth(string(r))
}

// docViewH is how many rows the document view has on screen — the
// terminal's height less the status bar — or 0 when that's unknown.
func (m *model) docViewH() int {
	return max(m.height-1, 0)
}

// clampDocTop keeps top within the document, and — when the view's
// height is known — no further down than the last screenful.
func (m *model) clampDocTop(l docLayout, top int) int {
	last := len(l.rows) - 1
	if h := m.docViewH(); h > 0 {
		last = len(l.rows) - h
	}
	return max(min(top, last), 0)
}

// docTopFor is the first row to show: the stored scroll position, or —
// when the cursor has moved since docTop was last synced (j/k, gg/G, a
// search, a goto) — the cursor card's first row.
func (m *model) docTopFor(l docLayout) int {
	if m.cursor != m.docCursor && m.cursor < len(l.starts) {
		return m.clampDocTop(l, l.starts[m.cursor])
	}
	return m.clampDocTop(l, m.docTop)
}

// syncDocScroll stores docTopFor's result, so a cursor move snaps the
// scroll position exactly once. Update defers it, which covers every
// path that moves the cursor.
func (m *model) syncDocScroll() {
	if m.outline || m.cursor == m.docCursor || len(m.cards) == 0 {
		return
	}
	m.docTop = m.docTopFor(m.docLayout())
	m.docCursor = m.cursor
}

// docScroll scrolls the document view by delta rows and makes the card
// owning the new top row current.
func (m *model) docScroll(delta int) {
	if len(m.cards) == 0 {
		return
	}
	l := m.docLayout()
	top := m.clampDocTop(l, m.docTopFor(l)+delta)
	m.docTop = top
	m.cursor = l.rows[top].card
	m.docCursor = m.cursor
}

// docPage is how far PgUp/PgDn scroll: a screenful, or navPageSize
// rows when the height is unknown.
func (m *model) docPage() int {
	if h := m.docViewH(); h > 0 {
		return h
	}
	return navPageSize
}

// docUp is k in the document view: back to the top of the current
// card when its first line has scrolled off, otherwise to the previous
// card. It reports whether it handled the key itself.
func (m *model) docUp() bool {
	if len(m.cards) == 0 {
		return false
	}
	l := m.docLayout()
	if m.docTopFor(l) <= l.starts[m.cursor] {
		return false
	}
	m.docTop = m.clampDocTop(l, l.starts[m.cursor])
	m.docCursor = m.cursor
	return true
}

// docScrollMsg is a mouse wheel tick over the document view.
type docScrollMsg struct{ delta int }

// docEvent is the document widget's onEvent: the wheel scrolls, a
// click opens the clicked card (me.Y is already its index, see
// docWidget.HandleEvent), and keys mean what they mean in the outline.
func (m *model) docEvent(e input.Event) tui.Msg {
	if me, ok := e.(input.MouseEvent); ok {
		switch me.Button {
		case input.MouseWheelUp:
			return docScrollMsg{delta: -docWheelStep}
		case input.MouseWheelDown:
			return docScrollMsg{delta: docWheelStep}
		case input.MouseLeft:
			if me.Y >= 0 {
				return clickCardMsg{idx: me.Y}
			}
		}
		return nil
	}
	return m.listEvent(e)
}

// docView is navView for the document view.
func (m *model) docView() tui.Node {
	l := m.docLayout()
	top := m.docTopFor(l)
	end := len(l.rows)
	if h := m.docViewH(); h > 0 {
		end = min(end, top+h)
	}

	ext := langExt(m.path, m.src)
	var search *regexp.Regexp
	if m.activeSearch != "" {
		search, _ = searchRegexp(m.activeSearch)
	}
	// Highlighting runs on whole bodies (a token can span lines), so
	// it's computed once per card on screen, not per row.
	type cardText struct {
		runes []rune
		spans []widget.StyleSpan
	}
	texts := map[int]cardText{}

	rows := make([]docPaintRow, 0, end-top)
	for k := top; k < end; k++ {
		r := l.rows[k]
		t, ok := texts[r.card]
		if !ok {
			body := m.cardBody(r.card)
			if m.cards[r.card].Kind != "" {
				t.spans = highlightsFor(ext, body, m.theme)
			}
			if search != nil {
				t.spans = mergeHighlights(t.spans, searchHighlights(search, body, m.theme))
			}
			t.runes = []rune(body)
			texts[r.card] = t
		}
		rows = append(rows, m.docBodyRow(l, k, t.runes, t.spans))
	}

	doc := tui.Component("doc", docProps{rows: rows, onEvent: m.docEvent}, func() tui.Widget {
		return &docWidget{}
	})
	help := m.statusBarNode(m.statusLine(m.navStatusText(false)), m.helpStyle())
	return tui.Box(layout.Vertical,
		tui.Child(layout.Fill(1), doc),
		tui.Child(layout.Length(1), help),
	)
}

// docBracket is the bracket glyph for row of card i: ┌ │ └ down a card,
// ╶ for a one-row card, and the heavy ┏ ┃ ┗ ╺ for the current one; a
// space on the blank lines that end a card (see docLayout's marks).
func docBracket(l docLayout, row, i int, current bool) string {
	if row >= l.marks[i] {
		return " "
	}
	first, last := row == l.starts[i], row == l.marks[i]-1
	glyphs := [4]string{"╶", "┌", "│", "└"}
	if current {
		glyphs = [4]string{"╺", "┏", "┃", "┗"}
	}
	switch {
	case first && last:
		return glyphs[0]
	case first:
		return glyphs[1]
	case last:
		return glyphs[3]
	}
	return glyphs[2]
}

// docBracketStyle colors card i's bracket by whether it has unsaved
// changes: the theme's primary color, bold, if so; a gray if not — the
// quiet border color, or for the current card the stronger muted one,
// bold, so its heavy bracket stands out from its background too. The ●
// among its hints says "changed" without color.
func (m *model) docBracketStyle(i int, bg cell.Style) cell.Style {
	st := bg
	switch {
	case m.isDirty(i):
		st.Fg = m.theme.Primary
		st.Attr |= cell.AttrBold
	case i == m.cursor:
		st.Fg = m.theme.Muted
		st.Attr |= cell.AttrBold
	default:
		st.Fg = m.theme.Border
	}
	return st
}

// currentCardBg is the current card's shade, the one card with its own
// background: a slight step from the theme's background (see themeFor),
// as strong as it can be with every color of the theme still at 4:1
// contrast on it (see TestEveryColorIsTheThemes).
func currentCardBg(theme style.Theme) cell.Color {
	if theme.Appearance == style.Light {
		return cell.RGBColor(245, 246, 248)
	}
	return cell.RGBColor(38, 42, 50)
}

// docHints are the runs right-aligned on card i's first row: the
// unsaved mark, the kind, dimmed, then each badge in its own color.
// short leaves out the kind, for a row with too little room for it.
func (m *model) docHints(i int, bg cell.Style, short bool) []docRun {
	c := m.cards[i]
	with := func(fg cell.Color) cell.Style {
		st := bg
		st.Fg = fg
		return st
	}
	var runs []docRun
	add := func(text string, st cell.Style) {
		if len(runs) > 0 {
			runs = append(runs, docRun{"  ", bg})
		}
		runs = append(runs, docRun{text, st})
	}
	if m.isDirty(i) {
		add(dirtyGlyph, with(m.theme.Primary))
	}
	if !short && c.Kind != "" {
		add(c.Kind, with(m.theme.Muted))
	}
	kind, title := m.noteKind(i), c.Title
	if m.notesFile.HasFlag(kind, title, flagTodo) {
		add(todoGlyph, with(m.theme.Accent))
	}
	if m.notesFile.HasFlag(kind, title, flagNeedsReview) {
		add(needsReviewGlyph, with(m.theme.Warning))
	}
	if body, ok := m.notesFile.Get(kind, title); ok && body != "" {
		add(noteGlyph, with(m.theme.Secondary))
	}
	if i < len(m.refs) && len(m.refs[i]) > 0 {
		add(fmt.Sprintf("%s %d", refGlyph, len(m.refs[i])), with(m.theme.Info))
	}
	return runs
}

// runsWidth is how many columns runs take.
func runsWidth(runs []docRun) int {
	w := 0
	for _, r := range runs {
		w += displayWidth(r.text)
	}
	return w
}

// docBodyRow is screen row k of the layout: the file line number (blank
// on a wrapped line's continuation rows) in Edit mode's gutter style,
// the card's bracket, then the text with its highlight spans — and, on
// a card's first row, its hints at the right edge, when they fit beside
// the text (without the kind, if only that fits; the status line names
// the current card in full).
func (m *model) docBodyRow(l docLayout, k int, body []rune, spans []widget.StyleSpan) docPaintRow {
	r := l.rows[k]
	gutter := strings.Repeat(" ", l.gutterW)
	if !r.cont {
		n := strconv.Itoa(l.firstLines[r.card] + r.line)
		gutter = strings.Repeat(" ", l.gutterW-1-len(n)) + n + " "
	}
	current := r.card == m.cursor
	bg := m.theme.Text()
	var fill *cell.Style
	if current {
		bg.Bg = currentCardBg(m.theme)
		fill = &bg
	}
	runs := []docRun{
		{gutter, m.theme.ChromeText()},
		{docBracket(l, k, r.card, current) + " ", m.docBracketStyle(r.card, bg)},
	}

	si := sort.Search(len(spans), func(i int) bool { return spans[i].End > r.start })
	var cur strings.Builder
	curStyle := bg
	col := 0 // tab stops count from the row's first text column
	for idx := r.start; idx < r.end && idx < len(body); idx++ {
		for si < len(spans) && idx >= spans[si].End {
			si++
		}
		st := bg
		if si < len(spans) && idx >= spans[si].Start {
			st = spans[si].Style
			if current && (st.Bg.Kind == cell.ColorKindDefault || st.Bg == m.theme.Background) {
				st.Bg = bg.Bg // a highlight keeps the card's background
			}
		}
		if st != curStyle && cur.Len() > 0 {
			runs = append(runs, docRun{cur.String(), curStyle})
			cur.Reset()
		}
		curStyle = st
		w := docCols(body[idx], col)
		if body[idx] == '\t' {
			cur.WriteString(strings.Repeat(" ", w))
		} else {
			cur.WriteRune(body[idx])
		}
		col += w
	}
	if cur.Len() > 0 {
		runs = append(runs, docRun{cur.String(), curStyle})
	}
	if k == l.starts[r.card] {
		runs = append(runs, m.docHintRuns(l, r.card, col, bg)...)
	}
	return docPaintRow{card: r.card, fill: fill, runs: runs}
}

// docHintRuns places card i's hints after a first row whose text takes
// col columns: right-aligned when the width is known, two spaces after
// the text otherwise (as in tests), and left out when even the short
// form doesn't fit.
func (m *model) docHintRuns(l docLayout, i, col int, bg cell.Style) []docRun {
	hints := m.docHints(i, bg, false)
	if m.width <= 0 {
		if len(hints) == 0 {
			return nil
		}
		return append([]docRun{{"  ", bg}}, hints...)
	}
	room := m.width - l.gutterW - docBracketW - col - 2 // 2: a gap after the text
	if runsWidth(hints) > room {
		hints = m.docHints(i, bg, true)
	}
	w := runsWidth(hints)
	if len(hints) == 0 || w > room {
		return nil
	}
	return append([]docRun{{strings.Repeat(" ", room-w+2), bg}}, hints...)
}

// docRun is a stretch of one row's text in one style.
type docRun struct {
	text  string
	style cell.Style
}

// docPaintRow is one fully styled row, ready to paint. fill, if set,
// paints the whole row's width first (the current card's background).
type docPaintRow struct {
	card int
	fill *cell.Style
	runs []docRun
}

type docProps struct {
	rows    []docPaintRow
	onEvent func(input.Event) tui.Msg
}

// docWidget paints the rows docView hands it, top to bottom, and is
// Nav's focused widget in the document view, like the outline's List.
type docWidget struct {
	docProps
}

func (w *docWidget) Reconcile(props any) bool {
	w.docProps = props.(docProps)
	return true
}

func (w *docWidget) Paint(p *cell.Painter) {
	width, height := p.Size()
	for y, row := range w.rows {
		if y >= height {
			break
		}
		if row.fill != nil {
			p.Fill(0, y, width, 1, ' ', *row.fill)
		}
		x := 0
		for _, run := range row.runs {
			x += p.Text(x, y, run.text, run.style)
		}
	}
}

// HandleEvent hands every event to onEvent, with a mouse event's Y
// translated from a screen row into the index of the card it belongs
// to (-1 past the last row), as widget.List does for its items.
func (w *docWidget) HandleEvent(e input.Event) tui.Cmd {
	if me, ok := e.(input.MouseEvent); ok {
		card := -1
		if me.Y >= 0 && me.Y < len(w.rows) {
			card = w.rows[me.Y].card
		}
		me.Y = card
		e = me
	}
	if w.onEvent == nil {
		return nil
	}
	msg := w.onEvent(e)
	if msg == nil {
		return nil
	}
	return func() tui.Msg { return msg }
}

func (w *docWidget) Focusable() bool { return true }
func (w *docWidget) SetFocused(bool) {}
