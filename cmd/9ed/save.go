package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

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
	var buf bytes.Buffer
	buf.Grow(len(m.src))
	for i, c := range m.cards {
		content := m.src[c.Span[0]:c.Span[1]]
		if v, ok := m.edited[i]; ok {
			content = []byte(v)
		}
		buf.Write(content)
		// A card's original span always ends at the next card's start,
		// which (for every current Segmenter) is a line boundary — so
		// content ending without '\n' only happens after an edit that
		// stripped the trailing newline (e.g. the user's last keystroke
		// left the cursor mid-line at the card's end). Without this,
		// that missing newline silently glues the next card's first
		// line onto this one — observed live: an edited var-block card
		// missing its trailing '\n' swallowed the following card
		// entirely into a comment once reassembled and re-parsed.
		if i < len(m.cards)-1 && len(content) > 0 && content[len(content)-1] != '\n' {
			buf.WriteByte('\n')
		}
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
	if v.gen != m.fileGen {
		return
	}
	if v.err != nil && !errors.Is(v.err, fs.ErrNotExist) {
		m.notice = "reload failed: " + v.err.Error()
		return
	}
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
	m.saving = false
	var next tui.Cmd
	if m.saveQueued {
		m.saveQueued = false
		next = m.requestSave()
	}

	if v.gen != m.fileGen {
		if v.err != nil {
			m.notice = fmt.Sprintf("earlier save of %s failed: %v", v.path, v.err)
		}
		return next
	}
	if v.err != nil {
		m.saveErr = v.err.Error()
		m.quitAfterSave = false
		return next
	}
	if v.conflict {
		m.diskConflict = true
		m.quitAfterSave = false
		return next
	}
	m.saveErr = ""
	m.disk, m.diskConflict = v.disk, false
	if !bytes.Equal(m.reassemble(), v.src) || !bytes.Equal(m.notesFile.Marshal(), v.notes) {
		m.notice = "saved — changes made while saving are still unsaved"
		m.quitAfterSave = false
		return next
	}
	m.src, m.cards, m.edited, m.noteEdited, m.cursorPos = v.src, v.cards, nil, nil, nil
	m.refs = deck.References(m.src, m.cards)
	if m.cursor >= len(m.cards) {
		m.cursor = max(len(m.cards)-1, 0)
	}
	m.view.publish(m.path, m.src, m.cards, m.edited)
	if m.quitAfterSave && next == nil {
		return tui.Quit()
	}
	return next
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

	writeSidecar := len(m.noteEdited) > 0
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

// atomicWrite writes data to path, preferring 9sh's namespace (see
// nsopen.go's nsSaveFile) when one is reachable — the write-side
// counterpart to run()'s nsReadFile, so a save honors the same /local
// rebind the read did instead of quietly falling back to the raw OS
// path underneath it. nsSaveFile reports found=false for the same
// reasons nsReadFile does (no 9sh, or an absolute path the namespace
// doesn't claim), in which case this falls through to atomicWriteOS
// exactly as before; found=true commits to whatever err it returns,
// nil or not, since falling back further would mean silently retrying
// through cwd (see nsopen.go's package doc comment).
func atomicWrite(path string, data []byte) error {
	if found, err := nsSaveFile(path, data); found {
		return err
	}
	return atomicWriteOS(path, data)
}

// removeFile deletes path, preferring 9sh's namespace for the same
// reason atomicWrite does (see nsRemoveFile). A path that is already
// absent is not an error.
func removeFile(path string) error {
	if found, err := nsRemoveFile(path); found {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// atomicWriteOS writes data to path by writing a temp file in the same
// directory (so the final rename is atomic — same filesystem) and
// renaming it into place, rather than truncating path directly: a
// crash or a full disk mid-write never leaves path partially
// overwritten. The temp file's permissions are set to match path's
// existing mode (falling back to 0644 for a brand-new file) so Save
// never silently strips e.g. an executable bit. No incremental writes
// ever happen outside this function — every 9ed Save is exactly one of
// these calls (via atomicWrite), matching the "no incremental disk
// writes" design decision.
//
// A symlink is followed first (see followSymlinks): the rename has to
// land on the file the link points to, or it would replace the link
// itself with a regular file and leave the real file unchanged.
func atomicWriteOS(path string, data []byte) error {
	path, err := followSymlinks(path)
	if err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".9ed-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) // no-op once the rename below succeeds

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// maxSymlinkHops bounds followSymlinks, the same limit Linux's own path
// resolution uses (ELOOP after 40), so a link cycle is an error rather
// than a hang.
const maxSymlinkHops = 40

// followSymlinks returns the path a chain of symlinks at path ends at.
// Unlike filepath.EvalSymlinks, the final target doesn't have to exist:
// saving through a dangling link creates the file it names. Only the
// last component is followed hop by hop; a symlinked directory earlier
// in the path needs no help, since the rename goes through it anyway.
func followSymlinks(path string) (string, error) {
	for range maxSymlinkHops {
		fi, err := os.Lstat(path)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			return path, nil // a regular file, or nothing there yet
		}
		target, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		path = target
	}
	return "", &os.PathError{Op: "save", Path: path, Err: syscall.ELOOP}
}
