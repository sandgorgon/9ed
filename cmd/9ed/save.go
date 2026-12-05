package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"

	"github.com/sandgorgon/tui/tui"

	"github.com/sandgorgon/9ed/deck"
)

// reassemble rebuilds the whole file from cards, in order: each card's
// current text (its edited override, or its original src span if
// untouched), concatenated. This is only correct because every
// Segmenter guarantees cards cover [0, len(src)) exactly, contiguously,
// non-overlapping (see deck.Segmenter's doc comment) — reassembly never
// has to reason about gaps or overlaps, just walk the deck in order.
func (m *model) reassemble() []byte {
	return reassembleCards(m.src, m.cards, m.edited)
}

// reassembleCards is reassemble for any buffer state: the 9P server's
// /body uses it on a snapshot.
func reassembleCards(src []byte, cards []deck.Card, edited map[int]string) []byte {
	var buf bytes.Buffer
	buf.Grow(len(src))
	for i, c := range cards {
		orig := src[c.Span[0]:c.Span[1]]
		content := orig
		if v, ok := edited[i]; ok {
			content = []byte(v)
			// A card that ended with a newline and was edited into one
			// that doesn't (the last keystroke left the cursor mid-line
			// at the card's end) gets it back. Without this, the next
			// card's first line is glued onto this one — observed live:
			// an edited var-block card missing its trailing '\n'
			// swallowed the following card entirely into a comment once
			// reassembled and re-parsed. An untouched card is written
			// exactly as read.
			if i < len(cards)-1 && len(content) > 0 && content[len(content)-1] != '\n' && bytes.HasSuffix(orig, []byte("\n")) {
				content = append(content, '\n')
			}
		}
		buf.Write(content)
	}
	return buf.Bytes()
}

// saveDoneMsg reports the outcome of a save Cmd (see saveCmd): either
// the freshly written+resegmented state to adopt, or an error to
// surface without touching any existing state.
//
// gen is m.fileGen when the save started: a result for a file that has
// since been replaced (a link followed, Ctrl+O) is ignored rather than
// adopted, or the old file's content would become the new file's. path
// names that file, for reporting such a stale failure. notes is the
// sidecar as it stood when the save started, written or not, so Update
// can tell whether a note changed while the save ran (see
// applySaveDone).
//
// conflict reports that nothing was written because the file changed on
// disk since 9ed read or last wrote it (see diskState); disk is the
// file's state right after a successful write.
type saveDoneMsg struct {
	gen      int
	path     string
	src      []byte
	notes    []byte
	cards    []deck.Card
	err      error
	conflict bool
	disk     diskState
}

// diskState is what the open file looked like on disk the last time 9ed
// read or wrote it, to notice someone else changing it before a save
// overwrites their change. known is false when that couldn't be found
// out (a Stat error other than "doesn't exist"), and then nothing is
// ever reported as changed.
type diskState struct {
	known, exists bool
	info          fileInfo
}

// statDisk reads loc's current diskState.
func statDisk(loc location) diskState {
	info, err := loc.fsys().Stat(loc.path)
	switch {
	case err == nil:
		return diskState{known: true, exists: true, info: info}
	case errors.Is(err, fs.ErrNotExist):
		return diskState{known: true}
	}
	return diskState{}
}

// changedFrom reports whether d is a different file state than before:
// created, deleted, or rewritten (size, mtime, or the namespace's
// version differ).
func (d diskState) changedFrom(before diskState) bool {
	if !d.known || !before.known {
		return false
	}
	if d.exists != before.exists {
		return true
	}
	return d.exists && (d.info.size != before.info.size ||
		!d.info.modTime.Equal(before.info.modTime) ||
		d.info.version != before.info.version)
}

// reloadedMsg is reloadCmd's result: the open file read again from disk.
type reloadedMsg struct {
	gen int
	src []byte
	err error
}

// reloadCmd reads the open file again, on its own goroutine.
func (m *model) reloadCmd() tui.Cmd {
	loc, gen := m.loc, m.fileGen
	return func() tui.Msg {
		src, err := loc.fsys().ReadFile(loc.path)
		return reloadedMsg{gen: gen, src: src, err: err}
	}
}

// requestReload is Ctrl+L: read the file again from disk, dropping
// unsaved edits. That is refused while there are any, unless a save
// has just found the file changed on disk (diskConflict), which is when
// dropping them is the point.
func (m *model) requestReload() tui.Cmd {
	if m.hasUnsavedChanges() && !m.diskConflict {
		m.notice = "unsaved changes — ^l reloads only a saved buffer, or after a disk conflict"
		return nil
	}
	return m.reloadCmd()
}

// applyReload replaces the buffer with the file as read again, staying
// on the same card where the file still has one.
func (m *model) applyReload(v reloadedMsg) {
	waiting := m.ctlReloads
	m.ctlReloads = nil
	answer := func(err error) {
		for _, w := range waiting {
			w <- err
		}
	}
	if v.gen != m.fileGen {
		answer(fmt.Errorf("the buffer has since switched to %s; not reloaded", m.path))
		return
	}
	if v.err != nil && !errors.Is(v.err, fs.ErrNotExist) {
		m.notice = "reload failed: " + v.err.Error()
		answer(v.err)
		return
	}
	defer answer(nil)
	cursor := m.cursor
	cards := m.seg.Segment(v.src)
	m.openFile(m.loc, v.src, m.seg, cards)
	m.cursor = min(cursor, max(len(cards)-1, 0))
	m.notice = "reloaded from disk"
}

// requestSave is how Update starts a save: at most one runs at a time.
// A save requested while one is still running is queued and started
// when that one finishes (see applySaveDone), so two writes of the same
// file can never land in the wrong order and leave the older content
// on disk.
func (m *model) requestSave() tui.Cmd {
	if m.saving {
		m.saveQueued = true
		return nil
	}
	m.saving = true
	return m.saveCmd()
}

// applySaveDone handles a finished save. A failure leaves every edit in
// place. A success adopts the saved content as the new baseline — but
// only if the buffer still matches what was saved: anything typed (or
// written over 9P) while the save ran isn't on disk, so clearing it
// would lose it. In that case the edits stay as they are, still marked
// unsaved, and the next Ctrl+S writes them.
func (m *model) applySaveDone(v saveDoneMsg) tui.Cmd {
	waiting := m.ctlSaves
	m.ctlSaves = nil
	if m.saveQueued {
		m.ctlSaves, m.ctlQueuedSaves = m.ctlQueuedSaves, nil
	}
	cmd := m.applySaveResult(v)
	var err error
	switch {
	case v.err != nil:
		err = v.err
	case v.conflict:
		err = errors.New("not saved: the file changed on disk since it was read; write save! to overwrite it")
	}
	for _, w := range waiting {
		w <- err
	}
	return cmd
}

// applySaveResult is applySaveDone's effect on the buffer. A save
// queued behind this one starts only after the result is applied: it
// has to compare the disk against what this save wrote (m.disk), or
// it would take this save's own write for someone else's and refuse.
func (m *model) applySaveResult(v saveDoneMsg) tui.Cmd {
	m.saving = false
	quit := m.applySaveOutcome(v)
	if m.saveQueued {
		m.saveQueued = false
		return m.requestSave()
	}
	if quit {
		return tui.Quit()
	}
	return nil
}

// applySaveOutcome records a finished save in the model, and reports
// whether save-and-quit should quit now.
func (m *model) applySaveOutcome(v saveDoneMsg) (quit bool) {
	if v.gen != m.fileGen {
		if v.err != nil {
			m.notice = fmt.Sprintf("earlier save of %s failed: %v", v.path, v.err)
		}
		return false
	}
	if v.err != nil {
		m.saveErr = v.err.Error()
		m.quitAfterSave = false
		return false
	}
	if v.conflict {
		m.diskConflict = true
		m.quitAfterSave = false
		return false
	}
	m.saveErr = ""
	m.disk, m.diskConflict = v.disk, false
	if !bytes.Equal(m.reassemble(), v.src) || !bytes.Equal(m.notesFile.Marshal(), v.notes) {
		m.notice = "saved — changes made while saving are still unsaved"
		m.quitAfterSave = false
		return false
	}
	m.src, m.cards, m.edited, m.noteEdited, m.cursorPos = v.src, v.cards, nil, nil, nil
	m.orphansEdited = false
	m.refs = deck.References(m.src, m.cards)
	if m.cursor >= len(m.cards) {
		m.cursor = max(len(m.cards)-1, 0)
	}
	m.publish()
	return m.quitAfterSave
}

// saveCmd reassembles the current deck and marshals the note sidecar
// (both synchronously — cheap, and Update is the only place it's safe
// to read m's fields) and returns a Cmd that does the actual disk I/O
// on its own goroutine, per tui.Model's contract that Update/View must
// never block on I/O directly. The sidecar is only written at all when
// a note was actually touched this session (m.noteEdited non-empty) —
// otherwise a file that's never had a note gets no .9an written for it,
// not an empty one. And when the touched notes leave nothing to
// persist (the last one was deleted), the sidecar file is removed
// rather than overwritten with an empty one.
func (m *model) saveCmd() tui.Cmd {
	path := m.path
	loc := m.loc
	seg := m.seg
	gen := m.fileGen
	expect, force := m.disk, m.forceSave
	m.forceSave = false
	newSrc := m.reassemble()

	writeSidecar := len(m.noteEdited) > 0 || m.orphansEdited
	sidecar := m.notesFile.Marshal()

	return func() tui.Msg {
		fail := func(err error) tui.Msg { return saveDoneMsg{gen: gen, path: path, err: err} }
		if !force && statDisk(loc).changedFrom(expect) {
			return saveDoneMsg{gen: gen, path: path, conflict: true}
		}
		if err := loc.fsys().WriteFile(loc.path, newSrc); err != nil {
			return fail(err)
		}
		// The source is already safely on disk by this point even if
		// the sidecar write below fails — only the note side would
		// stay unsaved (m.noteEdited isn't cleared on this error path,
		// so the next Save retries it; re-writing the already-current
		// source again is harmless).
		if writeSidecar {
			var err error
			if side := loc.sidecar(); len(sidecar) == 0 {
				err = side.fsys().Remove(side.path)
			} else {
				err = side.fsys().WriteFile(side.path, sidecar)
			}
			if err != nil {
				return fail(err)
			}
		}
		return saveDoneMsg{gen: gen, path: path, src: newSrc, notes: sidecar, cards: seg.Segment(newSrc), disk: statDisk(loc)}
	}
}

// applyCtl starts a command written to /ctl (see p9CtlMsg). A command
// that can start is answered when it finishes; one that can't is
// answered now.
func (m *model) applyCtl(v p9CtlMsg) tui.Cmd {
	if v.gen != m.fileGen {
		v.result <- fmt.Errorf("the buffer has since switched to %s; %q not applied", m.path, v.cmd)
		return nil
	}
	switch v.cmd {
	case "save", "save!":
		if v.cmd == "save!" {
			m.forceSave = true
		}
		if m.saving {
			m.ctlQueuedSaves = append(m.ctlQueuedSaves, v.result)
		} else {
			m.ctlSaves = append(m.ctlSaves, v.result)
		}
		return m.requestSave()
	case "reload", "reload!":
		if v.cmd == "reload" && m.hasUnsavedChanges() {
			v.result <- errors.New("not reloaded: the buffer has unsaved changes; write reload! to drop them")
			return nil
		}
		m.ctlReloads = append(m.ctlReloads, v.result)
		return m.reloadCmd()
	}
	v.result <- fmt.Errorf("unknown command %q; want save, save!, reload or reload!", v.cmd)
	return nil
}
