package main

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"

	"github.com/sandgorgon/tui/tui"

	"github.com/sandgorgon/9ed/deck"
	"github.com/sandgorgon/9ed/notes"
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
type saveDoneMsg struct {
	src   []byte
	cards []deck.Card
	err   error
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
	seg := m.seg
	newSrc := m.reassemble()

	writeSidecar := len(m.noteEdited) > 0
	var sidecar []byte
	if writeSidecar {
		sidecar = m.notesFile.Marshal()
	}

	return func() tui.Msg {
		if err := atomicWrite(path, newSrc); err != nil {
			return saveDoneMsg{err: err}
		}
		// The source is already safely on disk by this point even if
		// the sidecar write below fails — only the note side would
		// stay unsaved (m.noteEdited isn't cleared on this error path,
		// so the next Save retries it; re-writing the already-current
		// source again is harmless).
		if writeSidecar {
			var err error
			if len(sidecar) == 0 {
				err = removeFile(notes.SidecarPath(path))
			} else {
				err = atomicWrite(notes.SidecarPath(path), sidecar)
			}
			if err != nil {
				return saveDoneMsg{err: err}
			}
		}
		return saveDoneMsg{src: newSrc, cards: seg.Segment(newSrc)}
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
