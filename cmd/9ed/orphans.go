// Orphaned notes: a note is keyed to its card's kind and title (see
// package notes), so renaming a card leaves its note keyed to a card
// that's gone. The .9an file keeps it, but no card shows it. Nav's
// status line counts them, and 'N' lists them: Enter attaches the
// selected one to the current card, 'd' deletes it. Both are unsaved
// changes until Ctrl+S, like any note edit.
//
// The picker has the link picker's shape (a plain List, 'q' to leave —
// see bufferPickerKeyEvent on why not Esc).

package main

import (
	"fmt"
	"strings"

	"github.com/sandgorgon/9ed/notes"

	"github.com/sandgorgon/tui/input"
	"github.com/sandgorgon/tui/layout"
	"github.com/sandgorgon/tui/tui"
	"github.com/sandgorgon/tui/widget"
)

type startOrphanPickerMsg struct{}
type orphanPickerUpMsg struct{}
type orphanPickerDownMsg struct{}
type orphanAttachMsg struct{}
type orphanDeleteMsg struct{}
type orphanPickerBackMsg struct{}

// orphanedNotes lists the notes whose card isn't in the file: no card
// has their kind (as noteKind numbers it) and title.
func (m *model) orphanedNotes() []notes.Entry {
	entries := m.notesFile.Entries()
	if len(entries) == 0 {
		return nil
	}
	cards := make(map[[2]string]bool, len(m.cards))
	for i, c := range m.cards {
		cards[[2]string{m.noteKind(i), c.Title}] = true
	}
	var out []notes.Entry
	for _, e := range entries {
		if !cards[[2]string{e.Kind, e.Title}] {
			out = append(out, e)
		}
	}
	return out
}

// updateOrphans handles the orphan picker's messages; ok is false for
// any other message.
func (m *model) updateOrphans(msg tui.Msg) (ok bool) {
	switch msg.(type) {
	case startOrphanPickerMsg:
		m.cancelPendingNav()
		m.orphanList = m.orphanedNotes()
		if len(m.orphanList) == 0 {
			m.notice = "no orphaned notes — every note matches a card"
			return true
		}
		m.pickingOrphans, m.orphanCursor, m.orphanStatus = true, 0, ""
	case orphanPickerUpMsg:
		m.orphanCursor = max(m.orphanCursor-1, 0)
		m.orphanStatus = ""
	case orphanPickerDownMsg:
		m.orphanCursor = min(m.orphanCursor+1, max(len(m.orphanList)-1, 0))
		m.orphanStatus = ""
	case orphanAttachMsg:
		m.attachOrphan()
	case orphanDeleteMsg:
		m.deleteOrphan()
	case orphanPickerBackMsg:
		m.pickingOrphans = false
	default:
		return false
	}
	return true
}

// attachOrphan moves the selected note onto the current card.
func (m *model) attachOrphan() {
	if m.orphanCursor >= len(m.orphanList) || len(m.cards) == 0 {
		return
	}
	card := m.cards[m.cursor]
	if card.Kind == newCardKind {
		// Its title will change when it's saved (see editNoteMsg).
		m.orphanStatus = "save the new card first: its title isn't final yet"
		return
	}
	e := m.orphanList[m.orphanCursor]
	if err := m.notesFile.Move(e.Kind, e.Title, m.noteKind(m.cursor), card.Title); err != nil {
		m.orphanStatus = "this card already has a note or flags — delete or move those first"
		return
	}
	if m.noteEdited == nil {
		m.noteEdited = make(map[int]bool)
	}
	m.noteEdited[m.cursor] = true
	m.pickingOrphans = false
	m.notice = fmt.Sprintf("note for %q attached to this card", e.Title)
}

// deleteOrphan deletes the selected note, leaving the picker open on
// the rest.
func (m *model) deleteOrphan() {
	if m.orphanCursor >= len(m.orphanList) {
		return
	}
	e := m.orphanList[m.orphanCursor]
	m.notesFile.Delete(e.Kind, e.Title)
	m.orphansEdited = true
	m.orphanList = m.orphanedNotes()
	m.orphanCursor = min(m.orphanCursor, max(len(m.orphanList)-1, 0))
	m.orphanStatus = fmt.Sprintf("deleted the note for %q (^s saves it)", e.Title)
	if len(m.orphanList) == 0 {
		m.pickingOrphans = false
		m.notice = m.orphanStatus
	}
}

func (m *model) orphanPickerKeyEvent(ke input.KeyEvent) tui.Msg {
	switch {
	case ke.Rune == 'q':
		return orphanPickerBackMsg{}
	case ke.Key == input.KeyUp || ke.Rune == 'k':
		return orphanPickerUpMsg{}
	case ke.Key == input.KeyDown || ke.Rune == 'j':
		return orphanPickerDownMsg{}
	case ke.Key == input.KeyEnter:
		return orphanAttachMsg{}
	case ke.Rune == 'd':
		return orphanDeleteMsg{}
	}
	return nil
}

// orphanPickerView lists the orphaned notes: the card each was for, and
// the start of its text.
func (m *model) orphanPickerView() tui.Node {
	rows := make([]string, len(m.orphanList))
	for i, e := range m.orphanList {
		text := strings.Join(strings.Fields(e.Body), " ")
		if len(e.Flags) > 0 {
			text = "[" + strings.Join(e.Flags, ", ") + "] " + text
		}
		rows[i] = fmt.Sprintf("%s: %-30s  %s", e.Kind, e.Title, text)
	}
	list := widget.List(rows, m.orphanCursor, widget.ListOptions{Theme: m.theme, Frameless: true}, func(e input.Event) tui.Msg {
		ke, ok := e.(input.KeyEvent)
		if !ok {
			return nil
		}
		return m.orphanPickerKeyEvent(ke)
	})
	status := fmt.Sprintf("notes with no matching card: %d", len(m.orphanList))
	if m.cursor < len(m.cards) {
		status += fmt.Sprintf(" — enter attaches one to card %d (%s)", m.cursor+1, m.cards[m.cursor].Title)
	}
	if m.orphanStatus != "" {
		status = m.orphanStatus
	}
	help := m.statusBarNode(status+"  —  j/k: move   enter: attach   d: delete   q: back", m.theme.ChromeText())
	return tui.Box(layout.Vertical,
		tui.Child(layout.Fill(1), list),
		tui.Child(layout.Length(1), help),
	)
}
