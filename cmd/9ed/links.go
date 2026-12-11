// Link navigation: 'l' from Nav mode lists the links in the current
// card (see deck.Links for what counts as one) and follows the selected
// one — a card named by anchor/symbol, a "path:line" in this file, or
// another file, which is opened *in place*: 9ed stays one process per
// buffer (see buffers.go), so following a cross-file link replaces
// this instance's file rather than spawning or switching to another.
// Each cross-file jump pushes a frame on m.backStack; Ctrl+O pops it.
// External URLs are listed (so the user can see they were recognized)
// but not opened. After the card's own links come the cards that
// mention this one (the ↩ badge's count; see deck.References), as
// jumps within the file. Every jump the picker makes — within the file
// or to another — pushes a frame on m.backStack.
//
// If another 9ed instance already has the target file open, the link is
// handed off to it instead (its /goto, the same path the buffer picker
// plumbs through): the jump shows up in *that* instance's terminal and
// this one stays exactly where it is — consistent with "a buffer is a
// process". If that instance turns out to be unreachable (a stale
// discovery file from a crash), the link is opened in place after all.
//
// Replacing the file is refused while there are unsaved changes: this
// is a single-buffer editor, so there's nowhere to keep them, and
// silently dropping them is worse than asking to save first. A hand-off
// replaces nothing, so it isn't subject to that.
//
// The picker mirrors the buffer picker's shape (buffers.go) — a plain
// List with the same 'q'-only exit, for the same Esc-redelivery reason
// bufferPickerKeyEvent documents — rather than inventing a second modal
// idiom.

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/sandgorgon/9ed/deck"
	"github.com/sandgorgon/9ed/notes"

	"github.com/sandgorgon/tui/input"
	"github.com/sandgorgon/tui/layout"
	"github.com/sandgorgon/tui/tui"
	"github.com/sandgorgon/tui/widget"
)

// startLinkPickerMsg is produced by listEvent on 'l' in Nav mode.
type startLinkPickerMsg struct{}
type linkPickerUpMsg struct{}
type linkPickerDownMsg struct{}
type linkPickerEnterMsg struct{}
type linkPickerBackMsg struct{}

// backLinkMsg is produced by listEvent on Ctrl+O in Nav mode: return to
// the file (and card) the last cross-file link was followed from.
type backLinkMsg struct{}

// fileFrame is one back-stack entry: where a cross-file link was
// followed from.
type fileFrame struct {
	loc    location
	cursor int // card index
}

// linkAction is what following a linkEntry does.
type linkAction int

const (
	linkNoAction linkAction = iota // recognized, but can't be followed (see linkEntry.note)
	linkToCard                     // move Nav's cursor to linkEntry.card
	linkToLine                     // goToLine(linkEntry.line)
	linkToFile                     // open linkEntry.link.Path in place, then land per Line/Anchor
)

// linkEntry is one row of the picker: a deck.Link plus what following
// it would do, resolved once when the picker opens.
type linkEntry struct {
	link   deck.Link
	action linkAction
	refBy  bool   // a card that mentions the current one, not a link in it
	card   int    // for linkToCard
	line   int    // for linkToLine
	note   string // for linkNoAction: why it can't be followed
}

// linkNamesFile reports whether a link's path names file. A path
// comment is as often written relative to the repository root
// ("deck/golang.go:27") as to the file's own directory, and 9ed has no
// idea where the root is — so a relative path matches if it names file
// from file's own directory, or is a trailing run of whole path
// components of file's path (on the same backend). An absolute or
// "~/…" path matches only the same location.
func linkNamesFile(linkPath string, file location) bool {
	if strings.HasPrefix(linkPath, "~/") {
		home, err := os.UserHomeDir()
		return err == nil && (location{path: filepath.Join(home, linkPath[2:])}) == file
	}
	if filepath.IsAbs(linkPath) {
		return resolveAbs(linkPath) == file
	}
	if resolveFrom(file, linkPath) == file {
		return true
	}
	rel := filepath.Clean(linkPath)
	if rel == ".." || strings.HasPrefix(rel, "../") {
		return false
	}
	return strings.HasSuffix(file.path, string(filepath.Separator)+rel)
}

// resolveLink decides what following l does in the open file.
func (m *model) resolveLink(l deck.Link) linkEntry {
	e := linkEntry{link: l}
	switch {
	case l.URL != "":
		e.note = "external URL — not opened from 9ed"
	case l.Path != "" && !linkNamesFile(l.Path, m.loc):
		e.action = linkToFile
	case l.Line > 0:
		e.action, e.line = linkToLine, l.Line
	case l.Anchor != "":
		if idx, ok := deck.ResolveAnchor(m.cards, l.Anchor); ok {
			e.action, e.card = linkToCard, idx
		} else {
			e.note = fmt.Sprintf("no card named %q in this file", l.Anchor)
		}
	default:
		e.note = "this file"
	}
	return e
}

// isBareLink reports whether l was written as a bare "path.ext:LINE" or
// "path.ext#anchor" — as opposed to a Markdown link or an @see/ref:
// marker, which say outright that a reference is meant.
func isBareLink(l deck.Link) bool {
	if l.URL != "" || l.Path == "" {
		return false
	}
	return !strings.HasPrefix(l.Text, "[") &&
		!strings.HasPrefix(l.Text, "@see") &&
		!strings.HasPrefix(l.Text, "ref:")
}

// currentCardLinks scans the selected card's *current* body (so
// unsaved edits count) with deck.Links.
func (m *model) currentCardLinks() []linkEntry {
	if len(m.cards) == 0 {
		return nil
	}
	body := []byte(m.cardBody(m.cursor))
	cards := []deck.Card{{Span: [2]int{0, len(body)}}}
	var out []linkEntry
	for _, l := range deck.Links(body, cards, filepath.Ext(m.path))[0] {
		// A bare path is only a guess from its shape ("example.com:443"
		// looks like file:line), so it counts as a link only if the
		// file is really there. Explicit forms are always listed, so a
		// broken one still shows up as broken.
		if isBareLink(l) && !linkNamesFile(l.Path, m.loc) {
			if _, err := m.locateLinkFile(l.Path); err != nil {
				continue
			}
		}
		out = append(out, m.resolveLink(l))
	}
	return out
}

// mentionEntries lists the cards that mention the current one, from
// the buffer's current text (so unsaved edits count), as picker rows.
func (m *model) mentionEntries() []linkEntry {
	if len(m.cards) == 0 {
		return nil
	}
	var text []byte
	cards := make([]deck.Card, len(m.cards))
	for i, c := range m.cards {
		start := len(text)
		text = append(text, m.cardBody(i)...)
		c.Span = [2]int{start, len(text)}
		cards[i] = c
	}
	refs := deck.References(text, cards)
	if m.cursor >= len(refs) {
		return nil
	}
	var out []linkEntry
	for _, i := range refs[m.cursor] {
		out = append(out, linkEntry{link: deck.Link{Text: refGlyph + " mentioned in"}, action: linkToCard, card: i, refBy: true})
	}
	return out
}

// describeLink renders an entry's destination for the picker row.
func (m *model) describeLink(e linkEntry) string {
	switch e.action {
	case linkToCard:
		return fmt.Sprintf("card %d: %s", e.card+1, m.cards[e.card].Title)
	case linkToLine:
		return fmt.Sprintf("line %d", e.line)
	case linkToFile:
		dest := "open " + e.link.Path
		switch {
		case e.link.Line > 0:
			dest += fmt.Sprintf(" at line %d", e.link.Line)
		case e.link.Anchor != "":
			dest += " at " + e.link.Anchor
		}
		return dest
	}
	return "(" + e.note + ")"
}

// linkHint says, for the picker's status line, what enter will do with
// the selected entry — the row itself only shows where it points.
func (m *model) linkHint(e linkEntry) string {
	switch e.action {
	case linkToCard:
		if e.refBy {
			return "this card is mentioned there — enter jumps to it (^o returns)"
		}
		return "enter jumps to that card in this file (^o returns)"
	case linkToLine:
		return "enter jumps to that line in this file (^o returns)"
	case linkToFile:
		return "enter opens that file (needs saved changes; ^o returns)"
	}
	if e.link.URL != "" {
		return "URL: shown for reference, 9ed doesn't open it"
	}
	return "can't be followed: " + e.note
}

// followLink acts on the selected entry: close the picker and move, or
// leave it open and say why not. The returned Cmd is non-nil only for a
// hand-off to another instance, whose result arrives as linkHandoffMsg.
func (m *model) followLink() tui.Cmd {
	if m.linkCursor < 0 || m.linkCursor >= len(m.linkList) {
		return nil
	}
	if m.handoffPending {
		return nil // a second Enter while the first hand-off is answered
	}
	e := m.linkList[m.linkCursor]
	switch e.action {
	case linkToCard:
		m.pickingLinks = false
		m.backStack = append(m.backStack, fileFrame{loc: m.loc, cursor: m.cursor})
		m.cursor = e.card
		m.gotoLineCursor = nil
	case linkToLine:
		m.pickingLinks = false
		m.backStack = append(m.backStack, fileFrame{loc: m.loc, cursor: m.cursor})
		m.goToLine(e.line)
	case linkToFile:
		return m.followFileLink(e.link, true)
	default:
		m.linkStatus = e.note
	}
	return nil
}

// locateLinkFile finds the file a cross-file link's path names,
// without reading it (the picker asks this of every bare link in a
// card, so it only checks that the file is there). An absolute path is
// placed by resolveArg's rule (see paths.go), and "~/…" is under the
// user's OS home directory. A relative one is tried against the open
// file's directory and then each of its ancestors, nearest first, on
// the open file's own backend — comments in a repository usually spell
// paths from the repo root, and 9ed doesn't know where that is. In the
// namespace the walk stops at the top-level entry (/local, /p, ...).
//
// A directory is never the link's file. A candidate that doesn't exist
// moves on to the next; any other failure (permission denied, the
// namespace unreachable) is reported if no candidate works out, rather
// than passed off as "not found".
func (m *model) locateLinkFile(link string) (location, error) {
	var cands []location
	switch {
	case filepath.IsAbs(link):
		cands = []location{resolveAbs(link)}
	case strings.HasPrefix(link, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return location{}, err
		}
		cands = []location{{path: filepath.Join(home, link[2:])}}
	default:
		for dir := m.loc.dir(); ; dir = dir.dir() {
			cands = append(cands, dir.join(link))
			if dir.isTop() {
				break
			}
		}
	}
	var firstErr error
	for _, c := range cands {
		info, err := c.fsys().Stat(c.path)
		switch {
		case err == nil && !info.isDir:
			return c, nil
		case err != nil && !errors.Is(err, fs.ErrNotExist) && firstErr == nil:
			firstErr = err
		}
	}
	if firstErr != nil {
		return location{}, firstErr
	}
	return location{}, fmt.Errorf("%s: not found", link)
}

// findOpenBuffer reports another running 9ed that has the file at loc
// open, by what its discovery file advertises (see discoveryContent):
// the same absolute path, and for a namespace file the same namespace
// — /p is a bind that another 9sh session may resolve differently. An
// OS file matches across sessions: it's the same file for everyone.
func findOpenBuffer(loc location) (pid int, ok bool) {
	ns := ""
	if loc.ns {
		if ns = os.Getenv(nsSockEnv); ns == "" {
			return 0, false
		}
	}
	for _, b := range discoverBuffers(os.Getpid()) {
		if b.ns == ns && filepath.IsAbs(b.path) && filepath.Clean(b.path) == loc.path {
			return b.pid, true
		}
	}
	return 0, false
}

// linkHandoffMsg is linkHandoffCmd's result. seq and gen say which
// hand-off this answers, and for which open file (see finishHandoff).
type linkHandoffMsg struct {
	seq  int
	gen  int
	link deck.Link
	pid  int
	line int
	err  error
}

// linkHandoffCmd sends "path:line" to pid's /goto from its own
// goroutine, so a wedged peer can't hang Update. The path makes the
// peer refuse the jump if it has since switched to another file,
// rather than jump in the wrong one. The link rides along so a failure
// can fall back to opening it here.
func linkHandoffCmd(seq, gen int, l deck.Link, pid int, target location, line int) tui.Cmd {
	return func() tui.Msg {
		err := writeGoto(pid, fmt.Sprintf("%s:%d", target.path, line))
		return linkHandoffMsg{seq: seq, gen: gen, link: l, pid: pid, line: line, err: err}
	}
}

// followFileLink takes l to its file: hand off to an instance that
// already has it open (when allowHandoff), else replace this one's file
// in place and land where l says. Every failure — file not found,
// anchor not in that file, unsaved changes — is detected before
// anything is replaced, so a refused jump leaves the current file
// exactly as it was.
func (m *model) followFileLink(l deck.Link, allowHandoff bool) tui.Cmd {
	loc, err := m.locateLinkFile(l.Path)
	if err != nil {
		m.linkStatus = err.Error()
		return nil
	}
	src, err := loc.fsys().ReadFile(loc.path)
	if err != nil {
		m.linkStatus = err.Error()
		return nil
	}
	seg := segmenterFor(loc.path, src)
	cards := seg.Segment(src)
	card := 0
	if l.Anchor != "" {
		idx, ok := deck.ResolveAnchor(cards, l.Anchor)
		if !ok {
			m.linkStatus = fmt.Sprintf("no card named %q in %s", l.Anchor, l.Path)
			return nil
		}
		card = idx
	}

	if allowHandoff {
		if pid, ok := findOpenBuffer(loc); ok {
			line := l.Line
			if line == 0 {
				line = cardFirstLine(src, cards[card].Span[0])
			}
			m.handoffSeq++
			m.handoffPending = true
			m.linkStatus = fmt.Sprintf("handing off to pid %d…", pid)
			return linkHandoffCmd(m.handoffSeq, m.fileGen, l, pid, loc, max(line, 1))
		}
	}

	if m.hasUnsavedChanges() {
		m.linkStatus = "unsaved changes — ^s to save, then follow"
		return nil
	}
	m.backStack = append(m.backStack, fileFrame{loc: m.loc, cursor: m.cursor})
	m.openFile(loc, src, seg, cards)
	m.pickingLinks = false
	if l.Line > 0 {
		m.goToLine(l.Line)
	} else {
		m.cursor = card
	}
	return nil
}

// finishHandoff applies linkHandoffMsg: on success the other instance
// has moved and this one stays put; on failure the link is opened here
// instead, and the notice says the peer couldn't be reached. A reply to
// an older hand-off is ignored, and one that arrives after the user has
// left the picker or the file only reports what happened: opening a
// file then would pull the user somewhere they've moved on from.
func (m *model) finishHandoff(v linkHandoffMsg) {
	if v.seq != m.handoffSeq {
		return
	}
	m.handoffPending = false
	if v.gen != m.fileGen || !m.pickingLinks {
		if v.err != nil {
			m.notice = fmt.Sprintf("pid %d unreachable — link not followed", v.pid)
		} else {
			m.notice = fmt.Sprintf("opened in pid %d at line %d", v.pid, v.line)
		}
		return
	}
	if v.err == nil {
		m.pickingLinks = false
		m.linkStatus = ""
		m.notice = fmt.Sprintf("opened in pid %d at line %d", v.pid, v.line)
		return
	}
	m.linkStatus = ""
	was := m.loc
	m.followFileLink(v.link, false)
	if m.loc != was {
		m.notice = fmt.Sprintf("pid %d unreachable — opened here", v.pid)
	} else if m.linkStatus != "" {
		m.linkStatus = fmt.Sprintf("pid %d unreachable; %s", v.pid, m.linkStatus)
	}
}

// goBack pops the back-stack and reopens the file it names, at the card
// the link was followed from. Like a forward jump it's refused while
// there are unsaved changes (reported via m.notice), and a file that
// has vanished or become unreadable leaves the stack and the current
// file untouched.
func (m *model) goBack() {
	if len(m.backStack) == 0 {
		m.notice = "nothing to go back to"
		return
	}
	if m.hasUnsavedChanges() {
		m.notice = "unsaved changes — ^s to save before going back"
		return
	}
	f := m.backStack[len(m.backStack)-1]
	if f.loc == m.loc {
		// A jump within this file: just move back.
		m.backStack = m.backStack[:len(m.backStack)-1]
		m.cursor = min(f.cursor, max(len(m.cards)-1, 0))
		m.gotoLineCursor = nil
		return
	}
	src, err := f.loc.fsys().ReadFile(f.loc.path)
	if err != nil {
		m.notice = "can't go back: " + err.Error()
		return
	}
	m.backStack = m.backStack[:len(m.backStack)-1]
	seg := segmenterFor(f.loc.path, src)
	cards := seg.Segment(src)
	m.openFile(f.loc, src, seg, cards)
	m.cursor = min(f.cursor, max(len(cards)-1, 0))
}

// readNotes loads path's .9an sidecar, or an empty one — best-effort,
// like run()'s own startup read: no sidecar, or any read failure, just
// means no notes.
func readNotes(loc location) *notes.Sidecar {
	side := loc.sidecar()
	if data, err := side.fsys().ReadFile(side.path); err == nil {
		return notes.Parse(data)
	}
	return notes.New()
}

// openFile replaces the model's file with path/src/cards, resetting
// everything that was specific to the old one: edits, cursor memory,
// search, selection, notes, and the published 9P snapshot. What
// deliberately survives is the yank register — copying a card in one
// file and pasting it in another is a main use of following a link —
// and the theme. Soft wrap goes back to the new file type's default
// (see softWrapDefault): a toggle made for prose shouldn't follow you
// into code, or vice versa.
func (m *model) openFile(loc location, src []byte, seg deck.Segmenter, cards []deck.Card) {
	m.cancelPendingNav()
	m.loc, m.path, m.src, m.seg, m.cards = loc, loc.String(), src, seg, cards
	m.fileGen++ // a save still running for the old file is now stale
	m.saveQueued, m.forceSave = false, false
	m.disk, m.diskConflict = statDisk(loc), false
	m.cursor = 0
	m.docTop, m.docCursor = 0, -1 // the document view starts at the first card
	m.editing, m.noteEditing = false, false
	m.searching, m.query, m.activeSearch = false, "", ""
	m.edited, m.noteEdited, m.cursorPos = nil, nil, nil
	m.orphansEdited, m.pickingOrphans = false, false
	m.gotoLineCursor = nil
	m.jumpGen++
	m.saveErr = ""
	m.clearEditSelection()
	m.notesFile = readNotes(loc)
	m.refs = deck.References(src, cards)
	m.softWrap = softWrapDefault(seg)
	m.publish()
	if m.onPathChange != nil {
		m.onPathChange(loc)
	}
}

// linkPickerKeyEvent is the picker List's onEvent — same key set as
// bufferPickerKeyEvent, and deliberately 'q' only (not Esc) to leave,
// for the reason documented there.
func (m *model) linkPickerKeyEvent(ke input.KeyEvent) tui.Msg {
	switch {
	case ke.Rune == 'q':
		return linkPickerBackMsg{}
	case ke.Key == input.KeyUp || ke.Rune == 'k':
		return linkPickerUpMsg{}
	case ke.Key == input.KeyDown || ke.Rune == 'j':
		return linkPickerDownMsg{}
	case ke.Key == input.KeyEnter:
		return linkPickerEnterMsg{}
	}
	return nil
}

// linkPickerView renders the picker: one row per link in the current
// card, with where it points.
func (m *model) linkPickerView() tui.Node {
	titles := make([]string, len(m.linkList))
	for i, e := range m.linkList {
		text := strings.Join(strings.Fields(e.link.Text), " ")
		titles[i] = fmt.Sprintf("%-32s → %s", text, m.describeLink(e))
	}
	list := widget.List(titles, m.linkCursor, widget.ListOptions{Theme: m.theme, Frameless: true}, func(e input.Event) tui.Msg {
		ke, ok := e.(input.KeyEvent)
		if !ok {
			return nil
		}
		return m.linkPickerKeyEvent(ke)
	})

	status := "no links in this card, and no card mentions it"
	if m.linkCursor >= 0 && m.linkCursor < len(m.linkList) {
		status = fmt.Sprintf("link %d/%d: %s", m.linkCursor+1, len(m.linkList), m.linkHint(m.linkList[m.linkCursor]))
	}
	if m.linkStatus != "" {
		status = m.linkStatus
	}
	help := m.statusBarNode(status+"  —  j/k: move   enter: follow   q: back", m.theme.ChromeText())

	return tui.Box(layout.Vertical,
		tui.Child(layout.Fill(1), list),
		tui.Child(layout.Length(1), help),
	)
}
