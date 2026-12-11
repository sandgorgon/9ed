// Command 9ed is a segmented/card TUI text editor: `9ed <file>` decomposes
// the file into structurally meaningful cards (see package deck) instead
// of editing it as an undifferentiated block of lines. Nav mode navigates
// the card list; Enter focuses the current card in Edit mode for direct
// text editing, 'n' focuses it in Note mode instead to edit a markdown
// annotation for it (see package notes), Esc returns to Nav from either;
// 'f'/'r' directly toggle the todo/needs-review flags on the current
// card without leaving Nav. Ctrl+S reassembles every card back into the
// file and writes it atomically, alongside the file's .9an sidecar if
// any note or flag changed; 't' toggles the light/dark theme.
//
// Every running buffer also serves its own state over 9P (see fs9p.go) —
// a Unix-domain-socket server scriptable from kyu or any shell — and,
// under a 9sh session started with -listen-unix, can open and save
// files in that session's namespace (see paths.go for which paths go
// there, and fsys.go for how).
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sandgorgon/tui/cell"
	"github.com/sandgorgon/tui/input"
	"github.com/sandgorgon/tui/layout"
	"github.com/sandgorgon/tui/style"
	"github.com/sandgorgon/tui/term"
	"github.com/sandgorgon/tui/tui"
	"github.com/sandgorgon/tui/widget"

	"github.com/sandgorgon/9ed/deck"
	"github.com/sandgorgon/9ed/notes"
)

// version is overridden at build time via -ldflags "-X main.version=vX.Y.Z"
// (see .github/workflows/release.yml), matching 9sh's own convention —
// "dev" for a plain `go build`/`go run`; see versionString for `go install`.
var version = "dev"

// enableMouse/disableMouse turn on/off SGR mouse reporting (mode 1006)
// around tui.App.Run — App.Run doesn't enable mouse itself, since not
// every app wants click-to-focus, so an app that does has to ask for
// it; see tui's examples/gallery for the identical convention.
const (
	enableMouse  = "\x1b[?1000h\x1b[?1006h"
	disableMouse = "\x1b[?1000l\x1b[?1006l"
)

const helpText = `usage: 9ed <file>
       9ed <file>:<line>
       9ed [dir]
       9ed -h | --help
       9ed -version | --version

9ed decomposes <file> into structurally meaningful cards (see package
deck) instead of editing it as an undifferentiated block of lines.
Bare '9ed', or '9ed <dir>', opens a directory browser instead (see
"Browse mode" below) rather than requiring an exact file path.
'9ed <file>:<line>' opens straight into that line (the "path:line"
convention grep/compilers already use for their own output) — a
running 9ed can also be jumped to a line from outside via its 9P
server's writable /goto file, or from another instance via the buffer
picker's plumb prompt (see below).

Each running 9ed serves its buffer over 9P at
$XDG_RUNTIME_DIR/9ed/<pid>.sock: /tag, /body (the whole file with
unsaved edits), /cards/<n>/{title,lang,body} (body is writable),
/goto, and /ctl, which takes save, save! (overwrite a file changed on
disk), reload, or reload! (drop unsaved edits).

Under a 9sh session started with -listen-unix ($_9SH_UNIX_SOCK), a
relative path is still a file on disk, from the working directory
(the one 9sh's cd() put you in). An absolute path whose first element
is in the session's namespace (/local, /p, ...) is opened and saved
through the namespace; any other absolute path is a file on disk.

Nav mode (every card in full, one after another; 'v' for a
one-row-per-card outline instead):
  j/k, ↑/↓     previous / next card
  gg / G       first / last card
  {n}G         goto line n
  PgUp/PgDn    scroll a page (outline: move a page of cards)
  /            search titles and bodies (regexp; ignores case unless
               the query has a capital); ^r for replace
  click        select and edit the clicked card
  wheel        scroll up/down
  v            switch between document and outline view
  enter        edit current card
  n            edit current card's note
  N            list notes whose card was renamed away; enter attaches
               one to the current card, d deletes it
  f            toggle 'todo' flag on current card
  r            toggle 'needs-review' flag on current card
  u            revert current card's unsaved body edits
  y            copy current card
  x            cut current card (copy, then empty its body)
  p / P        paste card below / above (from 'y'/'x')
  o / O        insert card below / above
  b            list other running 9ed buffers
  l            list links in current card; enter to follow
  ^o           back to where a link was followed from
  t            toggle light/dark theme
  w            toggle line wrap
  ^s           save; if the file changed on disk since it was read,
               nothing is written and ^s again overwrites it
  ^l           reload the file from disk (refused with unsaved edits,
               unless a save just found the file changed)
  q, ^q        quit

Edit mode:
  esc          back to Nav
  ^↑ / ^↓      jump to previous / next card, staying in Edit
  ^n / ^p      jump to next / previous search match
  ^w           toggle line wrap (on by default for Markdown and plain
               text, off for code)
  ^c           copy selection
  ^x           cut selection
  ^v           paste (replaces selection, if any)
  ^s           save
  ^q           quit

Note mode (entered with 'n' from Nav):
  esc          back to Nav
  ^s           save
  ^q           quit

Browse mode (bare '9ed' or '9ed <dir>'):
  j/k, ↑/↓     move
  enter        open file, or go into directory
  backspace    up a level (also h, ←)
  q, ^q        quit without opening anything

Link picker (entered with 'l' from Nav):
  j/k, ↑/↓     move
  enter        follow (hands off to an instance that has the file open,
               else opens it in place — which needs a clean buffer)
  q            back
  What 'l' finds: path.go:42, path.go#name, [text](target),
  "@see Name" / "ref: Name", and https://... URLs (listed, not opened).
  Bare paths count only if the file exists. In code files only
  comments are scanned. After the links come the cards that mention
  this one (its ↩ badge); enter jumps there. ^o returns after any
  jump.

Buffer picker (entered with 'b' from Nav):
  j/k, ↑/↓     move
  enter        inspect selected buffer; then type a line, enter to jump it
  esc          (while inspecting) back to the list
  q            leave the picker
`

func main() {
	os.Exit(run())
}

// run holds everything that needs a deferred cleanup to actually fire
// — os.Exit does not run deferred calls, so main itself must never
// call it directly once there's a defer in scope (see serveBuffer's
// stop).
func run() int {
	if len(os.Args) == 2 && (os.Args[1] == "-version" || os.Args[1] == "--version") {
		fmt.Println("9ed " + versionString())
		return 0
	}
	if len(os.Args) == 2 && (os.Args[1] == "-h" || os.Args[1] == "--help") {
		fmt.Print(helpText)
		return 0
	}
	if len(os.Args) > 2 {
		if !strings.HasPrefix(os.Args[1], "-") {
			// Each 9ed is one buffer (see buffers.go): another file is
			// another 9ed, in its own terminal.
			fmt.Fprintln(os.Stderr, "9ed: one file per 9ed — run a 9ed for each file, in its own terminal ('b' lists the others)")
		}
		fmt.Fprintln(os.Stderr, "usage: 9ed [file[:line] | dir]  (9ed -h for help)")
		return 1
	}

	// Bare `9ed`, or `9ed <dir>`, browses (see browse.go). The argument
	// becomes a location first (see paths.go), so a namespace path like
	// /p is a directory here exactly when the namespace says so.
	var loc location
	var src []byte
	var targetLine int
	var hasLine bool
	if len(os.Args) == 1 {
		chosen, data, code, ok := browseAndOpen(resolveArg("."))
		if !ok {
			return code
		}
		loc, src = chosen, data
	} else {
		// "foo.go:42" (see plumb.go's parseFileLine) opens at a line,
		// the convention grep and compilers use for their own output.
		var arg string
		arg, targetLine, hasLine = parseFileLine(os.Args[1])
		loc = resolveArg(arg)
		info, err := loc.fsys().Stat(loc.path)
		switch {
		case err == nil && info.isDir:
			// "somedir:42" has no meaningful line; it's dropped.
			chosen, data, code, ok := browseAndOpen(loc)
			if !ok {
				return code
			}
			loc, src, hasLine = chosen, data, false
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			fmt.Fprintln(os.Stderr, "9ed:", err)
			return 1
		default:
			if src, err = readTarget(loc, arg); err != nil {
				fmt.Fprintln(os.Stderr, "9ed:", err)
				return 1
			}
		}
	}
	seg := segmenterFor(loc.path, src)

	writes := make(chan p9WriteMsg)
	gotos := make(chan p9GotoMsg)
	ctls := make(chan p9CtlMsg)
	m := newModel(loc.String(), src, seg, seg.Segment(src), writes, gotos)
	m.ctls = ctls
	m.loc = loc
	// The .9an sidecar is optional and best-effort — no such file (the
	// common case) or any read failure just means no notes for this
	// file, not an error opening it.
	m.notesFile = readNotes(loc)
	m.disk = statDisk(loc)
	if os.Getenv(nsSockEnv) != "" && !namespace.available() {
		m.notice = "9sh namespace unreachable — every path is an OS path"
	}
	// A second SIGWINCH watcher alongside tui.App's own (signal.Notify
	// delivers to every registered channel): App resizes its frame
	// buffer but never tells Update, and navView needs the width.
	resizeWatcher := term.NewWatcher()
	defer resizeWatcher.Stop()
	m.resizes = resizeWatcher.Resize()
	m.width, m.height = terminalSize()
	if hasLine {
		m.goToLine(targetLine)
	}
	m.publish()

	// The 9P surface is best-effort, not required to edit: a runtime
	// dir we can't create/listen on (e.g. an unwritable $XDG_RUNTIME_DIR)
	// degrades to "no scripting API this session," not a refusal to edit.
	if stop, err := serveBuffer(m.view, m.loc, writes, gotos, ctls); err != nil {
		fmt.Fprintln(os.Stderr, "9ed: warning: 9p server disabled:", err)
	} else {
		defer stop()
		m.onPathChange = updateDiscovery
	}

	app := tui.NewApp(m, 80, 24)
	fmt.Fprint(os.Stdout, enableMouse)
	defer fmt.Fprint(os.Stdout, disableMouse)
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "9ed:", err)
		return 1
	}
	return 0
}

// readTarget reads the file at loc (typed as asTyped) to edit it. A
// file that doesn't exist yet is a new, empty buffer that the first
// save creates — but only in a directory that exists, so a mistyped
// directory (`9ed srcc/`, `9ed srcc/foo.go`) is reported now, not when
// that save fails.
func readTarget(loc location, asTyped string) ([]byte, error) {
	src, err := loc.fsys().ReadFile(loc.path)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return src, err
	}
	if strings.HasSuffix(asTyped, "/") {
		return nil, fmt.Errorf("%s: no such directory", asTyped)
	}
	if info, derr := loc.fsys().Stat(loc.dir().path); derr != nil || !info.isDir {
		return nil, fmt.Errorf("%s: no such directory", loc.dir())
	}
	return nil, nil
}

// browseAndOpen runs the directory browser from dir until a file that
// can be opened is chosen. A file that can't be read sends the user
// back to its directory's listing with the error, rather than ending
// the program. ok=false means stop with exit status code: 0 when the
// user quit the browser, 1 when the browser itself failed.
func browseAndOpen(dir location) (loc location, src []byte, code int, ok bool) {
	msg := ""
	for {
		chosen, picked, err := runBrowse(dir, msg)
		if err != nil {
			fmt.Fprintln(os.Stderr, "9ed:", err)
			return location{}, nil, 1, false
		}
		if !picked {
			return location{}, nil, 0, false
		}
		data, err := readTarget(chosen, chosen.path)
		if err == nil {
			return chosen, data, 0, true
		}
		dir, msg = chosen.dir(), err.Error()
	}
}

// segmenterFor picks a deck.Segmenter by langExt (the file's extension,
// or what its name or #! line says it is), falling back to
// deck.PlainSegmenter (one whole-file card) for anything it doesn't
// recognize — the same "no structure found" shape every other Segmenter
// already degrades to, just applied unconditionally instead of refusing
// to open the file at all.
func segmenterFor(path string, src []byte) deck.Segmenter {
	switch langExt(path, src) {
	case ".go":
		return deck.GoSegmenter{}
	case ".md", ".markdown":
		return deck.MarkdownSegmenter{}
	case ".sh", ".bash":
		return deck.BashSegmenter{}
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx":
		return deck.CSegmenter{}
	case ".hs":
		return deck.HaskellSegmenter{}
	case ".kyu", ".ky":
		return deck.KyuSegmenter{}
	case ".py", ".pyi", ".pyw":
		return deck.PythonSegmenter{}
	case ".rs":
		return deck.RustSegmenter{}
	case ".js", ".mjs", ".cjs", ".jsx", ".ts", ".mts", ".cts", ".tsx":
		return deck.JSSegmenter{}
	case ".yaml", ".yml":
		return deck.YAMLSegmenter{}
	case ".toml":
		return deck.TOMLSegmenter{}
	default:
		return deck.PlainSegmenter{}
	}
}

// model is the editor's business state: which mode (Nav/Edit), which
// card is selected, and any edited card content. Everything else
// (TextArea's own selection/undo-redo, List's scroll offset) is
// ephemeral widget-retained state, not tracked here — see
// tui/docs/DESIGN.md §3.1 — with one deliberate exception: cursor
// position is mirrored into cursorPos via tui's OnCursorChange,
// specifically so it survives a remount (a cross-card jump) that would
// otherwise silently drop it. Two earlier attempts at this were made
// and reverted after live testing found two distinct tui bugs — see
// jumpCard's own doc comment in insert.go for the full history. Both
// are now fixed (tui v0.3.1 / v0.4.0); re-verified live before
// re-landing this a third time.
type model struct {
	// splitNoteSrc and splitNoteText cache splitNote's answer for the
	// src it was computed from (a new src, after a save or reload, is a
	// new slice), so a render doesn't reparse the file.
	splitNoteSrc  []byte
	splitNoteText string

	// loc is where the open file lives (see paths.go) — every read and
	// write of it goes there. path is how it's shown: loc.String() for
	// a file opened by link, or the path as typed on the command line.
	loc   location
	path  string
	src   []byte // original file content, never mutated except by a completed Save
	seg   deck.Segmenter
	cards []deck.Card

	cursor      int
	editing     bool
	noteEditing bool // see noteView; mutually exclusive with editing

	// showingHelp/helpCursor are the '?' full-screen keybinding
	// reference (see helpView) — only ever entered from bare Nav mode,
	// same as pickingBuffers/replacing/noteEditing, so mutually
	// exclusive with all of them. helpCursor drives its List's scroll
	// position exactly like m.cursor drives navView's, just scrolling
	// static reference text instead of selecting a card.
	showingHelp bool
	helpCursor  int

	// confirmingQuit gates a quit key (Ctrl+Q, or Nav's 'q') behind a
	// confirmation whenever hasUnsavedChanges() is true — see
	// confirmQuitView and Update's dedicated top-of-KeyEvent block.
	// Unlike showingHelp/pickingBuffers/replacing/noteEditing, this can
	// be entered from *any* of them (quitting is global), so it's
	// checked first in View's mode switch and Update's KeyEvent case
	// rather than being mutually exclusive with just one specific mode
	// — whatever mode was active underneath stays intact and resumes
	// exactly where it was if the user cancels (Esc/'n').
	confirmingQuit bool

	// quitAfterSave is set when confirmingQuit's 's' (save & quit) is
	// chosen — save is async (see saveCmd/saveDoneMsg), so the actual
	// tui.Quit() has to wait for saveDoneMsg to confirm it succeeded,
	// rather than firing right alongside the save request. A failed
	// save clears it instead of quitting, leaving the usual "save
	// failed: ..." status-line message (see statusLine) to explain why.
	quitAfterSave bool

	// pendingG is true right after a lone 'g' in Nav mode, waiting to
	// see if a second 'g' completes vim's "go to first card" — reset by
	// every other Update branch that represents a real alternate
	// action (see the navG case for why that reset can't just live
	// unconditionally at the top of Update instead), so an unrelated
	// 'g' somewhere later never falsely completes it.
	pendingG bool

	// pendingCount accumulates digit runes typed before 'G' — vim's
	// "{count}G" jumps to line {count} instead of the last card (see
	// goto.go) — reset the same way, and for the same reason, as
	// pendingG; see cancelPendingNav.
	pendingCount string

	// searching/query/preSearchCursor are the Nav-mode typeahead filter
	// (see search.go): '/' starts it, preSearchCursor is m.cursor at
	// that point so Esc can restore it, and query is what's been typed
	// so far.
	searching       bool
	query           string
	preSearchCursor int

	// enteringReplacement/replaceWith are the second field on the '/'
	// search line (see search.go's toggleReplaceFieldMsg, Ctrl+R):
	// enteringReplacement selects which field query characters go to,
	// replaceWith is what's been typed into the replacement field so
	// far. Both reset to false/"" on every startSearchMsg. A non-empty
	// replaceWith at commit time (see commitSearchMsg) starts the
	// confirm-replace walk (replace.go) instead of a plain search jump.
	enteringReplacement bool
	replaceWith         string

	// replacing/replaceDone and the replaceXxx fields below are
	// replace.go's confirm-each-match walk state, active between
	// startReplace and the flow ending (every match processed, or
	// aborted with 'q'/Esc) — see replace.go's own doc comment for the
	// full design. Mutually exclusive with editing/noteEditing/searching,
	// like they are with each other.
	replacing         bool
	replaceDone       bool
	replaceCandidates []int  // card indices with >=1 body match, fixed at startReplace
	replaceCandPos    int    // index into replaceCandidates of the card currently being walked
	replaceFrom       int    // rune offset in that card's body to resume searching from
	replacePending    [2]int // the current proposed match, valid whenever replacing && !replaceDone
	replaceCount      int    // accepted so far, for the closing summary
	replaceSkipped    int    // skipped so far, for the closing summary

	// pickingBuffers/bufferList/bufferCursor/bufferLoading/bufferInspect/
	// plumbLine/plumbResult are the cross-instance buffer picker's state
	// (buffers.go, item 8) — 'b' from Nav mode opens it. bufferInspect
	// is nil while browsing the list; non-nil once an inspectBufferCmd
	// has resolved for the selected entry (see bufferPickerKeyEvent for
	// how that split routes keys).
	pickingBuffers bool
	bufferList     []discoveredBuffer
	bufferCursor   int
	bufferLoading  bool
	bufferInspect  *bufferStatus
	plumbLine      string
	plumbResult    string

	// pickingLinks/linkList/linkCursor/linkStatus are the link picker's
	// state (links.go) — 'l' from Nav mode opens it. linkStatus is a
	// one-line message ("another file — ...") shown in place of the
	// count when following an entry isn't possible.
	pickingLinks bool
	linkList     []linkEntry
	linkCursor   int
	linkStatus   string

	// pickingOrphans/orphanList/orphanCursor/orphanStatus are the
	// orphaned-note picker's state (orphans.go) — 'N' from Nav opens it.
	// orphansEdited is set when one is deleted: a note change with no
	// card to mark in noteEdited, still an unsaved change.
	pickingOrphans bool
	orphanList     []notes.Entry
	orphanCursor   int
	orphanStatus   string
	orphansEdited  bool

	// backStack is the cross-file link history (see links.go's
	// followFileLink/goBack); Ctrl+O pops it. onPathChange, if set, is
	// told whenever openFile replaces m.path, so the buffer's
	// discovery file (see serveBuffer) doesn't keep advertising the old
	// one. notice is a one-line message appended to the Nav status
	// line, cleared by the next keypress.
	backStack    []fileFrame
	onPathChange func(loc location)
	notice       string

	// handoffSeq numbers link hand-offs to other instances, and
	// handoffPending is set while one awaits its reply (see
	// finishHandoff): a second Enter doesn't send another, and a late
	// reply to an old one is ignored.
	handoffSeq     int
	handoffPending bool

	// activeSearch is the last *committed* search pattern (m.query at the
	// moment Enter confirmed it), kept around after m.searching goes
	// false so Ctrl+N/Ctrl+P (see jumpToMatch) keep working while editing
	// — matching Vim's "n/N reuse the last search" convention. Left
	// untouched by Esc-cancelling an in-progress retype; only a new
	// committed search replaces it.
	activeSearch string

	// jumpGen forces editView's TextArea to remount when the shown
	// card's Span alone can't tell it changed: opening another file
	// (see openFile), whose first card can have the old one's Span.
	jumpGen int

	// liveEdit is the change editView's mounted TextArea applies next
	// (see liveEditCard); liveEditSeq numbers them. Changing the text
	// or cursor this way, rather than remounting with a new Value,
	// keeps the card's Ctrl+Z history and makes the change itself one
	// undo step.
	liveEdit    widget.TextAreaEdit
	liveEditSeq int

	// gotoLineCursor/gotoLineCard (see goto.go's goToLine and search.go's
	// setJumpTarget) are the rune offset within a card's body the cursor
	// should open at, and which card that applies to — editView only
	// honors gotoLineCursor when gotoLineCard == cursor, so every other
	// edit-mode-entry/transition path (enterEditMsg, insertMsg, jumpCard,
	// Esc) clears gotoLineCursor to nil, or a later plain Enter reopening
	// the same card would incorrectly reapply a stale line target instead
	// of the normal default cursor position.
	gotoLineCursor *int
	gotoLineCard   int

	// cursorPos remembers each card's last-known cursor position (a
	// rune offset into its body, the same unit InitialCursor/
	// OnCursorChange both use), captured continuously via editView's
	// TextArea OnCursorChange — so leaving a card via jumpCard (or Esc
	// to Nav and back via Enter) and returning to it restores where you
	// were, instead of always landing at the default start position.
	// Keyed by card index, same convention and same insertCard/
	// removeCard-driven reindexing as m.edited (see shiftKeysForInsert/
	// shiftKeysForRemove) — deck.Card has no stabler identity within
	// one unsaved session. Cleared wholesale on a successful Save,
	// since indices are meaningless once the deck resegments; unlike
	// gotoLineCursor, never cleared by an individual mode transition —
	// this is meant to persist across exactly those.
	cursorPos map[int]int

	// edited holds a card's current text once it diverges from its
	// original src[Span[0]:Span[1]] slice — sparse, since most cards in
	// a session are never touched. Keyed by index into cards. Cleared
	// on a successful Save, since src/cards are resynced to it then.
	edited map[int]string

	// register/hasSel/selStart/selEnd are clipboard.go's cut/copy/paste
	// state. register is 9ed's own single yank slot, shared by Nav
	// mode's whole-card 'y'/'x'/'p'/'P' and Edit mode's selection-level
	// Ctrl+Insert/Shift+Insert/Ctrl+Shift+Insert — never cleared on Save
	// (unlike m.edited), matching a real clipboard's "survives until
	// the next copy" lifetime rather than a per-session edit tracker's.
	// hasSel/selStart/selEnd mirror the currently-mounted card's active
	// selection, fed continuously by editView's TextArea
	// OnSelectionChange (tui v0.9.0, tui#42) exactly the way cursorPos
	// is fed by OnCursorChange — see clearEditSelection for why these
	// have to be reset on every fresh mount rather than left to update
	// themselves.
	register string
	hasSel   bool
	selStart int
	selEnd   int

	saveErr string // last save's error, if any; cleared by the next successful save

	// saving is true while a save Cmd is running, and saveQueued when
	// another Ctrl+S arrived meanwhile (see requestSave). fileGen counts
	// files opened in this process (see openFile); a save result from
	// an earlier file is ignored (see applySaveDone).
	saving     bool
	saveQueued bool
	fileGen    int

	// disk is the open file's state on disk as of the last read or
	// write (see diskState). A save that finds it changed writes
	// nothing and sets diskConflict, which the status line reports
	// until the next Ctrl+S (forceSave: overwrite) or Ctrl+L (reload).
	disk         diskState
	diskConflict bool
	forceSave    bool

	// notesFile holds this file's .9an sidecar (see package notes) —
	// always non-nil, empty when no sidecar exists yet. Loaded once at
	// startup (see run()); noteView's OnChange (see noteChangedMsg)
	// mutates it live, the same way editView's OnChange keeps m.edited
	// current — neither hits disk until Save.
	notesFile *notes.Sidecar

	// noteEdited marks which cards (by cursor index, same convention as
	// m.edited) have had their .9an entry touched this session — a note
	// edit or a flag toggle, either one — separate from m.edited because
	// neither affects reassemble/src at all, only whether Save needs to
	// rewrite the sidecar. Feeds the same dirty indicator m.edited does
	// (see isDirty), and is cleared alongside it on a successful Save.
	noteEdited map[int]bool

	// refs is deck.References(src, cards): for card i, the indices of
	// other cards whose body mentions cards[i].Name. Recomputed
	// whenever src/cards actually change (construction, a successful
	// Save) — never on every keystroke/insert, matching References'
	// own "load/save time, not live" design. Can run shorter than
	// cards immediately after an insertCard (which grows cards without
	// touching src) — every reader must bounds-check against len(refs)
	// rather than assume it tracks cards 1:1 at all times.
	refs [][]int

	// theme is the active color theme (see themeFor), dark or light
	// per style.DetectAppearance's $COLORFGBG-based guess (see
	// newModel), and flippable at runtime with 't' (see the
	// input.KeyEvent case in Update) — every render reads m.theme rather
	// than calling style.DefaultDark() directly, so the toggle actually
	// takes effect.
	theme style.Theme

	// view publishes path/src/cards/edited for the 9P server (its own
	// goroutine — see bufferview.go/fs9p.go) to read safely; called
	// after Update handles anything that changes one of those fields.
	// cursor/editing/saveErr are pure UI state, not published.
	view *bufferView

	// writes is the receive side of a cardBodyFile's Close-time commit
	// (see fs9p.go's p9WriteMsg) — Init's waitForP9Write Cmd is the
	// only reader, on tui's single event-loop goroutine, same as every
	// other model mutation.
	writes chan p9WriteMsg

	// gotos is /goto's Close-time commit (see fs9p.go's p9GotoMsg,
	// plumb.go) — Init's waitForP9Goto Cmd is the only reader, same
	// single-goroutine convention as writes.
	gotos chan p9GotoMsg

	// ctls is /ctl's Close-time commit (see fs9p.go's p9CtlMsg), read
	// by Init's waitForP9Ctl Cmd — nil (never read) unless run() sets it.
	// ctlSaves are the /ctl saves waiting on the save under way, and
	// ctlQueuedSaves those waiting on the one queued behind it;
	// ctlReloads wait on the reload under way. Each is answered when
	// its save or reload finishes (see answerCtlSaves, applyReload).
	ctls                                 chan p9CtlMsg
	ctlSaves, ctlQueuedSaves, ctlReloads []chan<- error

	// width is the terminal's column count, kept current by resizes
	// (see navrow.go's waitForResize) so navView can fit each row to it.
	// 0 means unknown — rows are then left whole, as in tests.
	width   int
	height  int
	resizes <-chan struct{}

	// outline is whether Nav shows the one-row-per-card outline (a
	// List) instead of the default document view (see docview.go);
	// toggled by 'v'. docTop is the document view's scroll position, in
	// rows; docCursor is m.cursor as of docTop's last sync, so a cursor
	// move can be told apart from a scroll (see docTopFor).
	outline   bool
	docTop    int
	docCursor int

	// softWrap is whether Edit mode word-wraps long lines rather than
	// scrolling them sideways (tui's TextAreaOptions.SoftWrap). Starts
	// from the file type (see softWrapDefault) and is toggled by 'w' in
	// Nav, Ctrl+W in Edit.
	softWrap bool
}

// softWrapDefault is whether a file opened with seg starts with soft
// wrap on: prose (Markdown, and plain text — anything 9ed has no
// structure for) wraps; code, where a wrapped line reads as two
// statements and sideways scrolling is the norm, doesn't.
func softWrapDefault(seg deck.Segmenter) bool {
	switch seg.(type) {
	case deck.MarkdownSegmenter, deck.PlainSegmenter:
		return true
	}
	return false
}

// toggleSoftWrap flips Edit mode's soft wrap and says so on the status
// line, since in the Nav outline nothing on screen changes.
func (m *model) toggleSoftWrap() {
	m.softWrap = !m.softWrap
	if m.softWrap {
		m.notice = "wrap: on"
	} else {
		m.notice = "wrap: off"
	}
}

func newModel(path string, src []byte, seg deck.Segmenter, cards []deck.Card, writes chan p9WriteMsg, gotos chan p9GotoMsg) *model {
	theme := themeFor(style.DetectAppearance(os.Getenv))
	return &model{
		loc: resolveArg(path), path: path, src: src, seg: seg, cards: cards, theme: theme,
		view: &bufferView{}, writes: writes, gotos: gotos,
		notesFile: notes.New(),
		refs:      deck.References(src, cards),
		softWrap:  softWrapDefault(seg),
	}
}

// toggleTheme flips between the light and dark defaults — a plain swap,
// not a 3-way cycle back through auto-detection: once the user has
// picked one for this session, that choice sticks until they toggle
// again, regardless of what $COLORFGBG says.
func (m *model) toggleTheme() {
	if m.theme.Appearance == style.Light {
		m.theme = themeFor(style.Dark)
	} else {
		m.theme = themeFor(style.Light)
	}
}

// themeFor is 9ed's theme for an appearance: tui's default, made opaque,
// so 9ed owns every color on its screen — the text and the background
// as well as the roles — rather than leaving plain text and the
// background to the terminal. Mixing the two could make text vanish:
// the terminal's dark default text on 9ed's dark current-card shade,
// in a light terminal whose appearance $COLORFGBG doesn't report. See
// BaseColors. The light theme's background is pure white, a little
// brighter than tui's, leaving room for the current card's shade (see
// currentCardBg) with every color still at 4:1 contrast on it.
func themeFor(a style.Appearance) style.Theme {
	t := style.Default(a)
	if a == style.Light {
		t.Background = cell.RGBColor(255, 255, 255)
	}
	return t.Opaque()
}

// BaseColors makes 9ed's theme color every cell (tui.BaseColorer):
// anything painted without a foreground or background, blank space
// included, gets the theme's.
func (m *model) BaseColors() (fg, bg cell.Color) {
	return m.theme.Foreground, m.theme.Background
}

// cardBody returns card i's current text: the edited version if one
// exists, otherwise its original span out of src.
func (m *model) cardBody(i int) string {
	if v, ok := m.edited[i]; ok {
		return v
	}
	c := m.cards[i]
	return string(m.src[c.Span[0]:c.Span[1]])
}

func (m *model) setEdited(i int, value string) {
	if m.edited == nil {
		m.edited = make(map[int]string)
	}
	m.edited[i] = value
}

// revertCard discards card i's unsaved body edits — 'u' from Nav mode,
// backlog item 6 ("undo is per-card and ephemeral"). TextArea's own
// undo/redo is scoped to one mounted widget instance and fully private
// (no exported hook — same "no widget in this library returns a
// handle" constraint the tui maintainer stated declining tui#18's
// query-method half), so it can't be extended to survive leaving a
// card; this is a deliberately simpler, coarser fix at the model level
// instead of trying to graft a second undo system onto Edit mode.
//
// Not a multi-step undo stack — one step only, confirmed with the
// user: reverting always restores the card to what cardBody already
// falls back to once m.edited has no entry for it (the original
// src slice, or the just-saved content if this is a post-Save edit —
// see saveDoneMsg's handling, which resyncs src/cards to match). That
// fallback already *is* "how this card looked before any edits this
// session," so reverting needs nothing more than clearing the entry —
// no separate checkpoint snapshot to keep in sync. A no-op if the card
// has no body edit (note-only edits and flags are untouched; this is
// scoped to body content, not the sidecar). Resets on Save naturally,
// same as m.edited itself, rather than surviving across saves — this
// is a per-session convenience, not the start of real version history,
// which the project has deliberately left to 9vcs (see
// [[feedback_no_git_projection]]) rather than improvising here.
func (m *model) revertCard(i int) {
	if _, dirty := m.edited[i]; !dirty {
		return
	}
	delete(m.edited, i)
	m.publish()
}

// isDirty reports whether card i has an unsaved change — either its
// body (m.edited) or its note (m.noteEdited). Both feed the same
// indicator: from the status line's point of view, either one means
// Ctrl+S has something to write.
func (m *model) isDirty(i int) bool {
	_, bodyDirty := m.edited[i]
	return bodyDirty || m.noteEdited[i]
}

// hasUnsavedChanges reports whether Ctrl+S has anything at all to
// write — any card's body or note. Shared by dirtyMark (the status
// line's indicator) and Update's quit gate (confirmingQuit): quitting
// with nothing dirty skips the confirmation entirely.
func (m *model) hasUnsavedChanges() bool {
	return len(m.edited) > 0 || len(m.noteEdited) > 0 || m.orphansEdited
}

// tryQuit is the shared entry point for every quit key (Ctrl+Q, Nav's
// 'q') — quits immediately if there's nothing unsaved, otherwise opens
// the confirmingQuit gate (see confirmQuitView) instead of quitting
// outright.
func (m *model) tryQuit() tui.Cmd {
	if !m.hasUnsavedChanges() {
		return tui.Quit()
	}
	m.confirmingQuit = true
	return nil
}

// dirtyMark is the whole-deck "unsaved" indicator for the status line —
// separate from, and in addition to, the per-card dirty markers in
// navView, which show *which* cards changed rather than just whether
// anything did.
// splitNote explains a file shown as one card because it doesn't parse:
// for kyu, the parse error 9sh would give ("kyu: line 3: echo is a
// function: write echo(\"hi\") (shown as one card)"), so the reason
// is in view where the file is being edited. It's "" otherwise. It
// describes the file as last read or saved, as the cards do.
func (m *model) splitNote() string {
	if len(m.cards) != 1 || len(m.src) == 0 {
		return ""
	}
	if ext := langExt(m.path, m.src); ext != ".ky" && ext != ".kyu" {
		return ""
	}
	if len(m.splitNoteSrc) != len(m.src) || &m.splitNoteSrc[0] != &m.src[0] {
		m.splitNoteSrc, m.splitNoteText = m.src, ""
		if err := deck.KyuError(m.src); err != nil {
			m.splitNoteText = "kyu: " + err.Error() + " (shown as one card)"
		}
	}
	return m.splitNoteText
}

func (m *model) dirtyMark() string {
	if m.hasUnsavedChanges() {
		return " [unsaved]"
	}
	return ""
}

// noteKind is the kind card i's note is keyed by in the sidecar: its
// own Kind, numbered when earlier cards share its kind and title (see
// notes.KindFor), so two `func init()` cards keep separate notes.
func (m *model) noteKind(i int) string {
	c := m.cards[i]
	n := 1
	for _, prev := range m.cards[:i] {
		if prev.Kind == c.Kind && prev.Title == c.Title {
			n++
		}
	}
	return notes.KindFor(c.Kind, n)
}

// finalizeNoteEdit drops the current card's sidecar entry entirely if
// editing left its note empty AND it has no flag set either — rather
// than persisting a blank "# kind: title" header with nothing under it
// — mirroring abandonEmptyInsert's "don't keep an empty placeholder"
// choice for a card inserted and then left untouched. Checking Annotated
// rather than just an empty body matters once flags exist: a
// flagged-but-note-less card must survive leaving Note mode with an
// empty note, not have its flag silently wiped along with the blank
// body.
func (m *model) finalizeNoteEdit() {
	card := m.cards[m.cursor]
	if !m.notesFile.Annotated(m.noteKind(m.cursor), card.Title) {
		m.notesFile.Delete(m.noteKind(m.cursor), card.Title)
	}
}

// helpStyle renders the status line in the theme's Error color after a
// failed save, ChromeText otherwise — every caller wraps this in
// statusBarNode, whose StatusBar always overrides Bg with chromeBg
// (theme.Border) regardless of what's set here, so only Fg matters.
func (m *model) helpStyle() cell.Style {
	if m.saveErr != "" || m.diskConflict {
		return cell.Style{Fg: m.theme.Error}
	}
	return m.theme.ChromeText()
}

// statusLine adds the current messages — a notice, the last save's
// error, a disk conflict — to a status line of the form
// "<file and state>  —  <keys>". They go right after the file part,
// before the key list: Nav's key list alone is wider than most
// terminals, so anything after it would be cut off unseen.
func (m *model) statusLine(text string) string {
	var msgs string
	if m.notice != "" {
		msgs += "  " + m.notice
	}
	switch {
	case m.saveErr != "":
		msgs += "  save failed: " + m.saveErr
	case m.diskConflict:
		msgs += "  not saved: file changed on disk — ^s: overwrite it   ^l: reload it (drops your edits)"
	}
	if msgs == "" {
		return text
	}
	if head, keys, ok := strings.Cut(text, statusSep); ok {
		return head + msgs + statusSep + keys
	}
	return text + msgs
}

// statusSep separates a status line's file part from its key list.
const statusSep = "  —  "

// chromeBg is the background shared by every mode's bottom status/help
// bar and, in Edit mode, the line-number gutter (see editView) — the
// theme's own Border color, doubling here as a "this is UI chrome, not
// document content" tint so both read as one consistent panel distinct
// from the body/list text around them.
func (m *model) chromeBg() cell.Style {
	return cell.Style{Bg: m.theme.Border}
}

// statusBarNode wraps text in widget.StatusBar instead of a bare
// tui.Text so the bottom bar's background fills the row's full width
// (chromeBg) rather than stopping at the last painted glyph the way a
// plain Text node's paint does.
func (m *model) statusBarNode(text string, fg cell.Style) tui.Node {
	return widget.StatusBar([]widget.Segment{{Text: text, Style: fg}}, nil, nil, m.chromeBg())
}

func (m *model) Init() tui.Cmd {
	return tui.Batch(waitForP9Write(m.writes), waitForP9Goto(m.gotos), waitForP9Ctl(m.ctls), waitForResize(m.resizes))
}

// WindowTitle implements tui.WindowTitler: the file being edited,
// marked the same way the status line marks unsaved work. tui.App.Run
// writes it whenever it changes, and restores the terminal's previous
// title when 9ed exits.
func (m *model) WindowTitle() string {
	return "9ed: " + filepath.Base(m.path) + m.dirtyMark()
}

// waitForP9Write is the long-running "listen for an external write"
// Cmd tui's docs/GUIDE.md calls for: it blocks on its own goroutine
// (never Update's) until a cardBodyFile.Close sends a request, returns
// it as the Msg Update's p9WriteMsg case applies, and — since Update
// reschedules it — is always listening again by the time the next
// write can arrive.
func waitForP9Write(writes <-chan p9WriteMsg) tui.Cmd {
	return func() tui.Msg {
		req, ok := <-writes
		if !ok {
			return nil
		}
		return req
	}
}

// waitForP9Goto is waitForP9Write's counterpart for /goto (see
// gotoFile.Close, fs9p.go) — same shape, same nil-channel behavior
// (blocks forever rather than panicking, for a bufferFS built without
// goto support, e.g. in tests that don't exercise this path).
func waitForP9Goto(gotos <-chan p9GotoMsg) tui.Cmd {
	return func() tui.Msg {
		req, ok := <-gotos
		if !ok {
			return nil
		}
		return req
	}
}

// waitForP9Ctl is waitForP9Write's counterpart for /ctl.
func waitForP9Ctl(ctls <-chan p9CtlMsg) tui.Cmd {
	return func() tui.Msg {
		req, ok := <-ctls
		if !ok {
			return nil
		}
		return req
	}
}

// navMsg/enterEditMsg are produced by the list's onEvent (see
// listEvent); editChangedMsg is produced by the textarea's OnChange
// (see editView) — never by Update's own global-key branch, so a
// focus-scoped keypress is never handled twice (the same split
// tui's examples/todo uses).
type navMsg int

const (
	navUp navMsg = iota
	navDown
	navG        // a lone 'g' — see model.pendingG
	navLast     // 'G'
	navPageUp   // PgUp
	navPageDown // PgDn
)

// navPageSize is how far PgUp/PgDn move the cursor — a fixed amount, not
// tied to the real viewport height: List already scrolls to keep the
// cursor row visible, so an exact match isn't needed for it to look and
// feel like a page jump.
const navPageSize = 10

// helpMsg is the '?' help screen's List onEvent output (see helpEvent)
// — read-only content, so unlike navMsg it only ever scrolls, never
// selects or edits anything.
type helpMsg int

const (
	helpUp helpMsg = iota
	helpDown
	helpPageUp
	helpPageDown
)

type enterEditMsg struct{}

// clickCardMsg is produced by listEvent on a left mouse click on a
// card row — idx is already translated from a screen row into the
// clicked item's index by widget.List.HandleEvent. Both selects and
// opens that card: the mouse equivalent of moving the cursor there
// with j/k then pressing Enter.
type clickCardMsg struct{ idx int }
type editChangedMsg struct{ value string }

// cursorMovedMsg is produced by editView's TextArea OnCursorChange
// whenever the cursor moves for any reason — a navigation key, a mouse
// click, or an edit that relocates it, not just on content change like
// editChangedMsg — so m.cursorPos can track it continuously, not just
// at the moment of leaving a card.
type cursorMovedMsg struct{ offset int }

// editNoteMsg is produced by listEvent on 'n' in Nav mode — the
// note-editing counterpart to enterEditMsg. noteChangedMsg is produced
// by noteView's TextArea OnChange, the counterpart to editChangedMsg.
type editNoteMsg struct{}
type noteChangedMsg struct{ value string }

// toggleFlagMsg is produced by listEvent on 'f'/'r' in Nav mode —
// toggling a user-authored badge (see flagTodo/flagNeedsReview) is a
// direct one-key action, not a mode to enter, unlike notes.
type toggleFlagMsg struct{ flag string }

// revertMsg is produced by listEvent on 'u' in Nav mode — see
// model.revertCard.
type revertMsg struct{}

// docMode is whether Nav is showing the document view rather than the
// outline — which search always uses (see docview.go).
func (m *model) docMode() bool { return !m.outline && !m.searching }

func (m *model) Update(msg tui.Msg) (tui.Model, tui.Cmd) {
	defer m.syncDocScroll()
	if m.updateOrphans(msg) {
		return m, nil
	}
	switch v := msg.(type) {
	case navMsg:
		switch v {
		case navUp:
			m.cancelPendingNav()
			if m.docMode() && m.docUp() {
				break
			}
			if m.cursor > 0 {
				m.cursor--
			}
		case navDown:
			m.cancelPendingNav()
			if m.cursor < len(m.cards)-1 {
				m.cursor++
			}
		case navG:
			// Every keypress reaches Update twice — once as the raw
			// input.KeyEvent (tui/app.go's HandleInput dispatches it
			// unconditionally, synchronously) and once, asynchronously,
			// as whatever Msg the focused widget's onEvent produced
			// (see listEvent) — so pendingG can't just be reset
			// unconditionally at the top of Update: by the time a
			// second 'g' press's own navG arrives, its *own* raw
			// KeyEvent dispatch would already have reset the flag the
			// first 'g' just set. Resetting it individually in every
			// *other* branch below (never in the raw KeyEvent case's
			// harmless fall-through, which is exactly what a lone 'g'
			// or 'j'/'k'/'o'/'O'/Enter's redundant raw echo hits)
			// avoids that. A pending count doesn't combine with 'g'
			// either way ("2g" isn't a sequence 9ed recognizes), so
			// it's simply dropped here.
			m.pendingCount = ""
			if m.pendingG {
				m.cursor = 0
				m.pendingG = false
			} else {
				m.pendingG = true
			}
		case navLast:
			// A pending count makes 'G' jump to that line instead of
			// the last card — vim's "{count}G" — see goto.go.
			if m.pendingCount != "" {
				n, _ := strconv.Atoi(m.pendingCount)
				m.pendingCount = ""
				m.goToLine(n)
				break
			}
			m.cancelPendingNav()
			m.cursor = max(len(m.cards)-1, 0)
		case navPageUp:
			m.cancelPendingNav()
			if m.docMode() {
				m.docScroll(-m.docPage())
				break
			}
			m.cursor = max(m.cursor-navPageSize, 0)
		case navPageDown:
			m.cancelPendingNav()
			if m.docMode() {
				m.docScroll(m.docPage())
				break
			}
			m.cursor = min(m.cursor+navPageSize, max(len(m.cards)-1, 0))
		}

	case docScrollMsg:
		m.cancelPendingNav()
		m.docScroll(v.delta)

	case helpMsg:
		last := len(helpLines()) - 1
		switch v {
		case helpUp:
			m.helpCursor = max(m.helpCursor-1, 0)
		case helpDown:
			m.helpCursor = min(m.helpCursor+1, max(last, 0))
		case helpPageUp:
			m.helpCursor = max(m.helpCursor-navPageSize, 0)
		case helpPageDown:
			m.helpCursor = min(m.helpCursor+navPageSize, max(last, 0))
		}

	case navDigitMsg:
		// Mirrors navG: a digit while pendingG was true cancels the
		// g-sequence rather than combining with it ("g2" isn't
		// meaningful either).
		m.pendingG = false
		m.pendingCount += string(rune(v))

	case enterEditMsg:
		m.cancelPendingNav()
		m.gotoLineCursor = nil
		if len(m.cards) > 0 {
			m.editing = true
			m.clearEditSelection()
		}

	case clickCardMsg:
		m.cancelPendingNav()
		if v.idx < 0 || v.idx >= len(m.cards) {
			break
		}
		m.cursor = v.idx
		m.gotoLineCursor = nil
		m.editing = true
		m.clearEditSelection()

	case editChangedMsg:
		m.setEdited(m.cursor, v.value)
		m.publish()

	case cursorMovedMsg:
		if m.cursorPos == nil {
			m.cursorPos = make(map[int]int)
		}
		m.cursorPos[m.cursor] = v.offset

	case editNoteMsg:
		m.cancelPendingNav()
		m.gotoLineCursor = nil
		// A freshly inserted, not-yet-saved placeholder (see insert.go)
		// has no real (Kind, Title) yet — Save's resegmentation is what
		// gives it one, so a note attached now would key against a
		// value about to change and immediately orphan itself.
		if len(m.cards) > 0 && m.cards[m.cursor].Kind != newCardKind {
			m.noteEditing = true
		}

	case noteChangedMsg:
		card := m.cards[m.cursor]
		m.notesFile.Set(m.noteKind(m.cursor), card.Title, v.value)
		if m.noteEdited == nil {
			m.noteEdited = make(map[int]bool)
		}
		m.noteEdited[m.cursor] = true

	case toggleFlagMsg:
		// Same orphaning risk as editNoteMsg's guard: a not-yet-saved
		// placeholder's (Kind, Title) is about to change on the next
		// Save.
		if len(m.cards) > 0 && m.cards[m.cursor].Kind != newCardKind {
			card := m.cards[m.cursor]
			m.notesFile.ToggleFlag(m.noteKind(m.cursor), card.Title, v.flag)
			if m.noteEdited == nil {
				m.noteEdited = make(map[int]bool)
			}
			m.noteEdited[m.cursor] = true
		}

	case revertMsg:
		if len(m.cards) > 0 {
			m.revertCard(m.cursor)
		}

	case startBufferPickerMsg:
		m.cancelPendingNav()
		m.pickingBuffers = true
		m.bufferList = discoverBuffers(os.Getpid())
		m.bufferCursor = 0
		m.bufferLoading = false
		m.bufferInspect = nil
		m.plumbLine = ""
		m.plumbResult = ""

	case bufferPickerUpMsg:
		m.bufferCursor = max(m.bufferCursor-1, 0)

	case bufferPickerDownMsg:
		m.bufferCursor = min(m.bufferCursor+1, max(len(m.bufferList)-1, 0))

	case bufferPickerEnterMsg:
		if len(m.bufferList) == 0 {
			break
		}
		m.bufferLoading = true
		return m, inspectBufferCmd(m.bufferList[m.bufferCursor].pid)

	case bufferInspectedMsg:
		m.bufferLoading = false
		if v.err != nil {
			m.bufferInspect = &bufferStatus{err: v.err.Error()}
		} else {
			m.bufferInspect = &bufferStatus{tag: v.tag}
		}
		m.plumbLine = ""
		m.plumbResult = ""

	case bufferPlumbedMsg:
		if v.err != nil {
			m.plumbResult = "error: " + v.err.Error()
		} else {
			m.plumbResult = fmt.Sprintf("jumped to line %d", v.line)
		}

	case bufferPickerBackMsg:
		// Only ever produced from the list view's own onEvent (see
		// bufferPickerKeyEvent) — the inspect view's Esc is handled
		// directly in Update's raw KeyEvent case instead, since it has
		// no focused widget to produce this Msg from. So m.bufferInspect
		// is always already nil by the time this fires.
		m.pickingBuffers = false

	case startLinkPickerMsg:
		m.cancelPendingNav()
		m.pickingLinks = true
		m.linkList = append(m.currentCardLinks(), m.mentionEntries()...)
		m.linkCursor = 0
		m.linkStatus = ""

	case linkPickerUpMsg:
		m.linkCursor = max(m.linkCursor-1, 0)
		m.linkStatus = ""

	case linkPickerDownMsg:
		m.linkCursor = min(m.linkCursor+1, max(len(m.linkList)-1, 0))
		m.linkStatus = ""

	case linkPickerEnterMsg:
		if cmd := m.followLink(); cmd != nil {
			return m, cmd
		}

	case linkHandoffMsg:
		m.finishHandoff(v)

	case linkPickerBackMsg:
		m.pickingLinks = false

	case backLinkMsg:
		m.cancelPendingNav()
		m.goBack()

	case insertMsg:
		m.cancelPendingNav()
		m.gotoLineCursor = nil
		idx, pos := 0, 0
		if len(m.cards) > 0 {
			idx, pos = m.cursor+1, m.cards[m.cursor].Span[1]
			if v == insertAbove {
				idx, pos = m.cursor, m.cards[m.cursor].Span[0]
			}
		}
		m.insertCard(idx, pos)
		m.cursor = idx
		m.editing = true
		m.clearEditSelection()
		m.publish()

	case copyCardMsg:
		if len(m.cards) > 0 {
			m.setRegister(m.cardBody(m.cursor))
		}

	case cutCardMsg:
		// Copy-then-empty, not a structural delete: 9ed's existing
		// convention (see removeCard's own doc comment) is that a card
		// with real content is removed by emptying its body and letting
		// Save's resegmentation drop it, never by splicing m.cards
		// directly — cutting a card reuses that exact path rather than
		// inventing an immediate-delete primitive 9ed doesn't otherwise
		// have. The card visibly stays in Nav's list (marked dirty)
		// until the next Save, same as any other body edit.
		if len(m.cards) > 0 {
			m.setRegister(m.cardBody(m.cursor))
			m.setEdited(m.cursor, "")
			m.publish()
		}

	case pasteCardMsg:
		// Mirrors insertMsg exactly, plus pre-filling the new card's
		// body from the register — a no-op with nothing registered yet,
		// so 'p'/'P' before any copy/cut never creates a stray empty
		// card (insertMsg's own 'o'/'O' is the direct way to do that).
		if m.register == "" {
			break
		}
		m.cancelPendingNav()
		m.gotoLineCursor = nil
		idx, pos := 0, 0
		if len(m.cards) > 0 {
			idx, pos = m.cursor+1, m.cards[m.cursor].Span[1]
			if v == pasteAbove {
				idx, pos = m.cursor, m.cards[m.cursor].Span[0]
			}
		}
		m.insertCard(idx, pos)
		m.cursor = idx
		m.setEdited(idx, m.register)
		m.editing = true
		m.clearEditSelection()
		m.publish()

	case selectionChangedMsg:
		m.hasSel, m.selStart, m.selEnd = v.ok, v.start, v.end

	case p9WriteMsg:
		if v.gen != m.fileGen {
			v.result <- fmt.Errorf("the buffer has since switched to %s; write not applied", m.path)
			return m, waitForP9Write(m.writes)
		}
		if v.cardIdx < 0 || v.cardIdx >= len(m.cards) {
			v.result <- fmt.Errorf("no such card %d", v.cardIdx)
			return m, waitForP9Write(m.writes)
		}
		if v.cardIdx == m.cursor {
			// The card may be open in Edit mode: show the write there
			// (as one undo step) rather than leaving the TextArea on
			// the old text, where the next keystroke would put it back.
			old := []rune(m.cardBody(v.cardIdx))
			cursor := min(m.liveCursorPos(), len([]rune(string(v.content))))
			m.liveEditCard(0, len(old), string(v.content), cursor)
			m.setCursorPos(v.cardIdx, cursor)
			m.clearEditSelection()
		}
		m.setEdited(v.cardIdx, string(v.content))
		m.publish()
		v.result <- nil
		return m, waitForP9Write(m.writes)

	case resizeMsg:
		m.width, m.height = v.cols, v.rows
		return m, waitForResize(m.resizes)

	case p9GotoMsg:
		// Applies regardless of current mode — same "external trigger
		// cuts across whatever the user's doing" precedent p9WriteMsg
		// above already sets (it updates m.edited unconditionally too,
		// not just while m.editing) — not gated on m.editing/m.searching/
		// m.replacing. goToLine itself never fails (an out-of-range line
		// just clamps, matching {n}G's own behavior), so there's nothing
		// for the result channel to report but success.
		if v.gen != m.fileGen {
			v.result <- fmt.Errorf("the buffer has since switched to %s; jump not applied", m.path)
			return m, waitForP9Goto(m.gotos)
		}
		m.goToLine(v.line)
		v.result <- nil
		return m, waitForP9Goto(m.gotos)

	case p9CtlMsg:
		return m, tui.Batch(m.applyCtl(v), waitForP9Ctl(m.ctls))

	case startSearchMsg:
		m.cancelPendingNav()
		m.searching = true
		m.query = ""
		m.preSearchCursor = m.cursor
		m.enteringReplacement = false
		m.replaceWith = ""

	case searchInputMsg:
		m.query += string(v.r)
		m.snapCursorToFiltered()

	case searchBackspaceMsg:
		if m.query != "" {
			r := []rune(m.query)
			m.query = string(r[:len(r)-1])
		}
		m.snapCursorToFiltered()

	case searchMoveMsg:
		f := m.filteredIndices()
		p := max(slices.Index(f, m.cursor), 0)
		if next := p + v.delta; next >= 0 && next < len(f) {
			m.cursor = f[next]
		}

	case toggleReplaceFieldMsg:
		m.enteringReplacement = !m.enteringReplacement

	case replaceInputMsg:
		m.replaceWith += string(v.r)

	case replaceBackspaceMsg:
		if m.replaceWith != "" {
			r := []rune(m.replaceWith)
			m.replaceWith = string(r[:len(r)-1])
		}

	case cancelSearchMsg:
		m.searching = false
		m.cursor = m.preSearchCursor

	case commitSearchMsg:
		if m.replaceWith != "" {
			m.startReplace()
			break
		}
		m.searching = false
		if len(m.filteredIndices()) == 0 {
			break
		}
		m.editing = true
		m.activeSearch = m.query
		m.gotoLineCursor = nil // see setJumpTarget's fallback below
		if re, ok := searchRegexp(m.query); ok {
			if matches := bodyMatches(re, m.cardBody(m.cursor)); len(matches) > 0 {
				// A body match exists: land the cursor on it rather than
				// the TextArea's own default (end of Value) — e.g. a
				// title-only match (no body hit) falls through with
				// gotoLineCursor left nil above, same as before this
				// feature existed.
				m.setJumpTarget(m.cursor, matches[0][0])
			}
		}

	case saveDoneMsg:
		return m, m.applySaveDone(v)

	case reloadedMsg:
		m.applyReload(v)

	case input.KeyEvent:
		// A notice (see model.notice) lives until the next keypress —
		// the raw key reaches Update before whatever Msg it produces, so
		// a notice set by that Msg survives to be seen.
		m.notice = ""
		// confirmingQuit fully owns every key while active, the same
		// "no focused widget, so nothing else can partially claim a key"
		// idiom m.replacing already uses (see confirmQuitView) — checked
		// before even the global Ctrl+Q/Ctrl+S below, since those are
		// exactly the keys this gate exists to intercept.
		if m.confirmingQuit {
			switch {
			case v.Rune == 's' || (v.Mod&input.ModCtrl != 0 && v.Rune == 's'):
				m.confirmingQuit = false
				m.quitAfterSave = true
				m.forceSave = m.diskConflict
				return m, m.requestSave()
			case v.Rune == 'q' || v.Rune == 'y' || (v.Mod&input.ModCtrl != 0 && v.Rune == 'q'):
				return m, tui.Quit()
			case (v.Key == input.KeyEsc && v.Mod == 0) || v.Rune == 'n':
				m.confirmingQuit = false
			}
			return m, nil
		}
		// Ctrl+Q is a global "get me out of here" regardless of mode —
		// Ctrl+C used to hold this job, but freeing it up is what lets
		// Edit mode claim Ctrl+C/X/V for copy/cut/paste below (see
		// clipboard.go's doc comment); confirmed free of both TextArea's
		// own key claims (handleKey has no 'q' case at all) and any
		// terminal-driver meaning (Ctrl+S already works as "save," not
		// XOFF, so software flow control is already disabled and Ctrl+Q
		// carries no leftover XON meaning either). Routed through
		// tryQuit rather than a bare tui.Quit() so unsaved work gates
		// behind confirmQuitView instead of vanishing silently.
		if v.Mod&input.ModCtrl != 0 && v.Rune == 'q' {
			return m, m.tryQuit()
		}
		// Ctrl+S saves from either mode — confirmed safe to let TextArea
		// also see it: handleKey's literal-insert case explicitly
		// excludes ModCtrl, and nothing else in its switch matches 's',
		// so it's a no-op there, never a stray inserted character.
		if v.Mod&input.ModCtrl != 0 && v.Rune == 's' {
			m.cancelPendingNav()
			// After a save found the file changed on disk, Ctrl+S
			// again is the user saying "overwrite it anyway".
			m.forceSave = m.diskConflict
			return m, m.requestSave()
		}
		// Ctrl+L: reload the file from disk (see requestReload).
		// Unclaimed by TextArea, and listEvent ignores Ctrl+letters.
		if v.Mod&input.ModCtrl != 0 && v.Rune == 'l' {
			m.cancelPendingNav()
			return m, m.requestReload()
		}
		if m.replacing {
			// No focused widget renders here (see replaceView's doc
			// comment on why), so every key reaches only this branch —
			// unlike editing/noteEditing, there's no "everything else
			// must reach the TextArea" fallthrough to preserve.
			if m.replaceDone {
				// Esc only, not "any key" as originally shipped — found
				// live while chasing an analogous bug in the buffer
				// picker (see bufferPickerKeyEvent's comment for the
				// full mechanism): tui's Dispatch calls Update then
				// render() *before* checking for a focused widget, so
				// whatever key ends replaceDone here — transitioning
				// from this view's 0 focusables to navView's List — gets
				// redelivered to that freshly-mounted List within the
				// same event. Nav's own listEvent has no bare-Esc case,
				// so Esc is the one key guaranteed harmless if
				// redelivered; almost anything else (Enter, 'o', a
				// digit) would silently trigger a real Nav action right
				// after the summary screen closes.
				if v.Key != input.KeyEsc || v.Mod != 0 {
					return m, nil
				}
				m.replacing = false
				m.replaceDone = false
				return m, nil
			}
			switch {
			case v.Rune == 'y':
				m.acceptReplace()
			case v.Rune == 'n':
				m.skipReplace()
			case v.Rune == 'a':
				m.replaceAllRemaining()
			case v.Rune == 'q', v.Key == input.KeyEsc && v.Mod == 0:
				m.replaceDone = true
			}
			return m, nil
		}
		if m.noteEditing {
			// Esc is the only way out of note-editing (entry is
			// Nav-only, so there's exactly one place to return to,
			// unlike Edit mode's cross-card jump — nothing else needed
			// here). Every other key must reach noteView's TextArea as
			// a literal character, same as m.editing below.
			if v.Key == input.KeyEsc && v.Mod == 0 {
				m.finalizeNoteEdit()
				m.noteEditing = false
				return m, nil
			}
			return m, nil
		}
		if m.editing {
			// Plain Esc (unmodified) is Edit->Nav. It deliberately is
			// NOT TextArea's own ReleaseKey (see editView) — the App
			// swallows whatever key IS configured as ReleaseKey before
			// Update ever sees it (tui/tui/app.go's rawKeyClaim/
			// HandleInput), so 9ed's own mode transition needs Esc to
			// reach here untouched.
			if v.Key == input.KeyEsc && v.Mod == 0 {
				// Backing out of a still-empty inserted card (see
				// insertMsg) removes it rather than leaving a blank
				// "new" row until the next Save — a UX nicety, not a
				// correctness requirement: Save's resegmentation would
				// drop it either way, since an untouched zero-width
				// span reassembles to nothing.
				m.abandonEmptyInsert()
				m.gotoLineCursor = nil
				m.editing = false
				return m, nil
			}
			// Ctrl+Up/Down jump to the previous/next card's body
			// without leaving Edit mode — confirmed free of TextArea's
			// own key claims as of tui v0.4.0 (widget/textarea.go's
			// handleKey has an explicit no-op case for Ctrl+Up/Down,
			// fixing a real bug in earlier tui versions where they fell
			// through to plain Up/Down and moved the widget's own
			// cursor too — see jumpCard's own doc comment for the full
			// history), so, like plain Esc, they reach here unclaimed.
			if v.Mod&input.ModCtrl != 0 && v.Key == input.KeyDown {
				m.jumpCard(1)
				return m, nil
			}
			if v.Mod&input.ModCtrl != 0 && v.Key == input.KeyUp {
				m.jumpCard(-1)
				return m, nil
			}
			// Ctrl+N/Ctrl+P jump to the next/previous occurrence of the
			// active search (see search.go's jumpToMatch) — distinct from
			// Ctrl+Up/Down's cross-card jump above, so the two don't
			// collide: this can move within the same card, that never
			// does.
			if v.Mod&input.ModCtrl != 0 && v.Rune == 'n' {
				m.jumpToMatch(1)
				return m, nil
			}
			if v.Mod&input.ModCtrl != 0 && v.Rune == 'p' {
				m.jumpToMatch(-1)
				return m, nil
			}
			// Ctrl+O: back to where a link was followed from (see
			// links.go's goBack) — available here too, not
			// just in Nav, because a "file:line" link lands in Edit
			// mode. Refused with unsaved changes, like following.
			if v.Mod&input.ModCtrl != 0 && v.Rune == 'o' {
				m.goBack()
				return m, nil
			}
			// Ctrl+W: toggle soft wrap — Nav's 'w', but a Ctrl chord
			// here since plain letters are text while editing.
			if v.Mod&input.ModCtrl != 0 && v.Rune == 'w' {
				m.toggleSoftWrap()
				return m, nil
			}
			// Ctrl+C/Ctrl+X/Ctrl+V: copy/cut/paste the active selection —
			// available here at all because quit moved to Ctrl+Q above;
			// see clipboard.go's doc comment for the full reasoning.
			if m.editClipboardKeyEvent(v) {
				return m, nil
			}
			return m, nil // never fall through to the 'q' check below:
			// 'q' must be an ordinary character while editing text.
		}
		if m.searching {
			// Every raw KeyEvent is dispatched to Update *and* delivered
			// to the focused List (tui always does both — see app.go's
			// handleInput); the List's own onEvent (listEvent/
			// searchKeyEvent) already turns query characters into
			// searchInputMsg via that second path. Without this guard, a
			// query letter that happens to match one of the checks below
			// fires it too: confirmed live in tmux that searching for a
			// pattern containing 'q' quit the whole app, and one
			// containing 't' silently flipped the theme, mid-keystroke.
			return m, nil
		}
		if m.pickingBuffers {
			if m.bufferInspect != nil {
				// The inspect sub-view mounts no focused widget (see
				// pickerView's own comment — same reasoning as
				// replaceView), so this raw case is the *only* place
				// its keys can be handled at all, not just a
				// dual-dispatch guard like the branches below.
				switch {
				case v.Key == input.KeyEsc && v.Mod == 0:
					m.bufferInspect = nil
					m.plumbLine = ""
					m.plumbResult = ""
				case v.Key == input.KeyEnter:
					if m.plumbLine == "" || m.bufferInspect.err != "" {
						break
					}
					n, err := strconv.Atoi(m.plumbLine)
					if err != nil || n <= 0 {
						m.plumbResult = "invalid line number"
						break
					}
					return m, plumbBufferCmd(m.bufferList[m.bufferCursor].pid, n)
				case v.Key == input.KeyBackspace:
					if m.plumbLine != "" {
						m.plumbLine = m.plumbLine[:len(m.plumbLine)-1]
					}
				case v.Key == input.KeyNone && v.Rune >= '0' && v.Rune <= '9':
					m.plumbLine += string(v.Rune)
				}
				return m, nil
			}
			// List view: the focused List already converts raw keys into
			// bufferPickerUpMsg/DownMsg/EnterMsg/BackMsg via its own
			// onEvent (bufferPickerKeyEvent) — tui delivers the same raw
			// key here too (the same dual-dispatch fact m.searching's own
			// guard above explains), so this branch exists purely to stop
			// it from also hitting the bare-'t'/'q' checks below (e.g.
			// 'q' backing out of the picker would otherwise quit 9ed
			// entirely instead of just leaving the picker).
			return m, nil
		}
		if m.pickingOrphans {
			// Same dual-dispatch guard as the link picker's below.
			return m, nil
		}
		if m.pickingLinks {
			// Same dual-dispatch guard as the buffer picker's list
			// view just above: the focused List turns raw keys into
			// linkPicker*Msg itself, so this only stops them reaching
			// the bare-'t'/'q' checks below.
			return m, nil
		}
		if m.showingHelp {
			// Esc, 'q', or '?' again all close it — mirrors the buffer
			// picker's list view (bare-key checks below must never see
			// these keys) and, unlike replaceDone's single-key-only
			// guard, there's no re-dispatch-into-a-freshly-mounted-
			// widget hazard here: helpView's own List remounts into
			// exactly the same navView List on close (same tree
			// position), so a redelivered close key would at worst be a
			// harmless miss in listEvent's switch.
			if (v.Key == input.KeyEsc && v.Mod == 0) || v.Rune == 'q' || v.Rune == '?' {
				m.showingHelp = false
			}
			return m, nil
		}
		if v.Rune == '?' {
			m.showingHelp = true
			m.helpCursor = 0
			return m, nil
		}
		if v.Rune == 't' {
			m.toggleTheme()
			return m, nil
		}
		if v.Rune == 'w' {
			m.toggleSoftWrap()
			return m, nil
		}
		if v.Rune == 'v' {
			m.outline = !m.outline
			m.docCursor = -1 // back in the document view, start at the current card
			return m, nil
		}
		if v.Rune == 'q' {
			return m, m.tryQuit()
		}
	}
	return m, nil
}

// confirmQuitView renders the quit-with-unsaved-changes gate — entered
// via confirmingQuit (Update's dedicated top-of-KeyEvent block)
// whenever a quit key is pressed while hasUnsavedChanges() is true.
// Same "no focused widget, plain Text" idiom replaceView's own summary
// screen uses (see its doc comment for why): s/q/y/n/esc all need to
// be claimed fully by Update, never partially reach some left-behind
// focused widget. Deliberately doesn't try to show the mode
// underneath (Nav/Edit/Note/...) — same "swap to a dedicated screen"
// precedent as replaceView's own confirm walk and noteView, rather
// than 9ed inventing a real modal/overlay concept for this one case.
func (m *model) confirmQuitView() tui.Node {
	msg := "Unsaved changes — s: save & quit   q: quit without saving   esc: cancel"
	return tui.Box(layout.Vertical,
		tui.Child(layout.Fill(1), tui.Box(layout.Vertical)),
		tui.Child(layout.Length(1), m.statusBarNode(msg, m.theme.ChromeText())),
	)
}

func (m *model) View() tui.Node {
	switch {
	case m.confirmingQuit:
		return m.confirmQuitView()
	case m.showingHelp:
		return m.helpView()
	case m.pickingBuffers:
		return m.pickerView()
	case m.pickingLinks:
		return m.linkPickerView()
	case m.pickingOrphans:
		return m.orphanPickerView()
	case m.replacing:
		return m.replaceView()
	case m.noteEditing:
		return m.noteView()
	case m.editing:
		return m.editView()
	default:
		return m.navView()
	}
}

func (m *model) navView() tui.Node {
	if m.docMode() {
		return m.docView()
	}
	indices := make([]int, len(m.cards))
	for i := range indices {
		indices[i] = i
	}
	if m.searching {
		indices = m.filteredIndices()
	}
	titles := make([]string, len(indices))
	rowStyles := make([]cell.Style, len(indices))
	cursorInList := 0
	cursorTruncated := false
	for pos, i := range indices {
		c := m.cards[i]
		mark := " "
		if m.isDirty(i) {
			mark = dirtyGlyph // unsaved body or note change
		}
		prefix := fmt.Sprintf("%s %-9s ", mark, c.Kind)
		row, truncated := fitNavRow(prefix, c.Title, m.cardBadges(i), m.width-navListChrome)
		titles[pos] = row
		rowStyles[pos] = m.cardBadgeStyle(i)
		if i == m.cursor {
			cursorInList = pos
			cursorTruncated = truncated
		}
	}

	list := widget.List(titles, cursorInList, widget.ListOptions{Theme: m.theme, RowStyles: rowStyles, Frameless: true}, m.listEvent)

	var help tui.Node
	if m.searching {
		help = m.statusBarNode(m.searchHelpLine(indices), m.helpStyle())
	} else {
		help = m.statusBarNode(m.statusLine(m.navStatusText(cursorTruncated)), m.helpStyle())
	}

	return tui.Box(layout.Vertical,
		tui.Child(layout.Fill(1), list),
		tui.Child(layout.Length(1), help),
	)
}

// navStatusText is Nav mode's status line before statusLine's notice/
// error suffix: the path and card count, then (in the document view,
// which has no header rows) the current card's kind and title, then
// the key hints — or, when
// the highlighted card's row had to be shortened (see fitNavRow), its
// full title in their place, since the hints are always one '?' away
// and the title is otherwise unreadable.
func (m *model) navStatusText(cursorTruncated bool) string {
	head := fmt.Sprintf("%s%s  (%d cards)", m.path, m.dirtyMark(), len(m.cards))
	if n := len(m.orphanedNotes()); n == 1 {
		head += "  1 orphaned note (N)"
	} else if n > 1 {
		head += fmt.Sprintf("  %d orphaned notes (N)", n)
	}
	head += statusSep
	if note := m.splitNote(); note != "" {
		head += note + statusSep
	}
	if cursorTruncated {
		return head + m.cards[m.cursor].Title
	}
	if m.docMode() {
		if m.cursor < len(m.cards) {
			c := m.cards[m.cursor]
			name := c.Title
			if c.Kind != "" && !strings.HasPrefix(name, c.Kind+" ") {
				name = c.Kind + " " + name // "H2 Install", but not "func func Total"
			}
			head += name + statusSep
		}
		return head + "j/k: card   PgUp/PgDn: scroll   v: outline   gg/G: first/last   {n}G: goto line   /: search   enter: edit   n: note   f/r: flag   u: revert   o/O: insert   b: buffers   ^s: save   t: theme   w: wrap   q: quit"
	}
	return head + "j/k: move   gg/G: first/last   PgUp/PgDn: page   v: document   {n}G: goto line   /: search   enter: edit   n: note   f/r: flag   u: revert   o/O: insert   b: buffers   ^s: save   t: theme   w: wrap   q: quit"
}

// Glyphs for Nav mode's list line — single-width in any monospace
// terminal font (tui's Painter already handles a genuinely wide rune
// correctly, per its own wcwidth-aware Text/SetCell, but these are
// picked to stay compact and universally renderable regardless).
const (
	dirtyGlyph = "●" // unsaved body or note change (replaces the old plain '*')
	noteGlyph  = "✎" // this card has a .9an note attached
	refGlyph   = "↩" // followed by a count: N other cards mention this one's Name

	todoGlyph        = "⚑" // this card is flagged flagTodo
	needsReviewGlyph = "⚠" // this card is flagged flagNeedsReview
)

// flagTodo and flagNeedsReview are the only user-authored badges 9ed
// knows about — a small, fixed vocabulary (package notes itself has no
// opinion on flag names; these are cmd/9ed's own choice). Toggled from
// Nav mode with 'f'/'r' (see listEvent), same guard against an unsaved
// insert placeholder that editNoteMsg uses, for the same orphaning
// reason.
const (
	flagTodo        = "todo"
	flagNeedsReview = "needs-review"
)

// cardBadges returns a compact, space-prefixed suffix noting card i's
// annotations for Nav mode's list line — the user-authored flags (see
// flagTodo/flagNeedsReview), then whether it has a note, then how many
// other cards mention it (see deck.References) — or "" when none apply.
// Purely informational: nothing here affects navigation or editing.
// Flags are listed first since they're a deliberate signal the user set
// ("pay attention to this"), ahead of the two passive, system-computed
// ones.
func (m *model) cardBadges(i int) string {
	c := m.cards[i]
	badges := ""
	if m.notesFile.HasFlag(m.noteKind(i), c.Title, flagTodo) {
		badges += "  " + todoGlyph
	}
	if m.notesFile.HasFlag(m.noteKind(i), c.Title, flagNeedsReview) {
		badges += "  " + needsReviewGlyph
	}
	// Get's ok reports "an entry exists," which is now true for a
	// flags-only, body-less entry too (see ToggleFlag) — the note glyph
	// specifically needs a real, non-empty body.
	if body, ok := m.notesFile.Get(m.noteKind(i), c.Title); ok && body != "" {
		badges += "  " + noteGlyph
	}
	if i < len(m.refs) && len(m.refs[i]) > 0 {
		badges += fmt.Sprintf("  %s %d", refGlyph, len(m.refs[i]))
	}
	return badges
}

// cardBadgeStyle returns the Nav-mode list row tint for card i, keyed to
// the most prominent thing cardBadges would show for it (same priority
// order: a user-set flag outranks the passive note/reference badges) —
// or the theme's plain Text() when the card has no badges at all. tui's
// widget.List is row-granular by design (see tui's own
// docs/proposals/text-region-styling.md, "List being row-granular
// already needs no sub-row span concept"), so individual badge glyphs
// within one row can't each carry their own color — tinting the whole
// row by its most important badge is the closest a row-granular List
// can get to "badges read as distinct."
func (m *model) cardBadgeStyle(i int) cell.Style {
	theme := m.theme
	c := m.cards[i]
	switch {
	case m.notesFile.HasFlag(m.noteKind(i), c.Title, flagNeedsReview):
		return cell.Style{Fg: theme.Warning}
	case m.notesFile.HasFlag(m.noteKind(i), c.Title, flagTodo):
		return cell.Style{Fg: theme.Accent}
	case i < len(m.refs) && len(m.refs[i]) > 0:
		return cell.Style{Fg: theme.Info}
	default:
		if body, ok := m.notesFile.Get(m.noteKind(i), c.Title); ok && body != "" {
			return cell.Style{Fg: theme.Secondary}
		}
	}
	return theme.Text()
}

func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "es"
}

// editKey is editView's TextArea Key — see the .Key call's own comment
// for why both fields are needed.
type editKey struct {
	span [2]int
	gen  int
}

func (m *model) editView() tui.Node {
	theme := m.theme
	card := m.cards[m.cursor]
	body := m.cardBody(m.cursor)

	var highlights []widget.StyleSpan
	if card.Kind != "" {
		highlights = highlightsFor(langExt(m.path, m.src), body, theme)
	}
	if m.activeSearch != "" {
		if re, ok := searchRegexp(m.activeSearch); ok {
			highlights = mergeHighlights(highlights, searchHighlights(re, body, theme))
		}
	}

	// gotoLineCursor (an explicit {n}G target — see goto.go's goToLine)
	// takes priority over a remembered cursorPos when both apply to
	// this card: a deliberate, specific request beats "restore where I
	// happened to be." Every other edit-mode-entry path clears
	// gotoLineCursor, but the card-match check here is the actual
	// guard. Otherwise, cursorPos restores the last-known position for
	// a card being revisited (jumpCard, or Esc-to-Nav-and-back)
	// instead of always defaulting to the start.
	var initialCursor *int
	switch {
	case m.gotoLineCursor != nil && m.gotoLineCard == m.cursor:
		initialCursor = m.gotoLineCursor
	default:
		if pos, ok := m.cursorPos[m.cursor]; ok {
			initialCursor = &pos
		}
	}

	// Gutter shows the file-absolute line number (not restarting at 1
	// per card) — the only version actually useful for correlating with
	// go build/grep -n/stack trace output. lineIdx is 0-based within
	// this card's own body (confirmed reading tui's gutterWidth/
	// paintGutterRow), so it's offset by the card's own starting line,
	// computed once here rather than per visible row.
	firstLine := cardFirstLine(m.src, card.Span[0])
	gutterStyle := theme.ChromeText()
	gutter := func(lineIdx int) (string, cell.Style) {
		return strconv.Itoa(firstLine + lineIdx), gutterStyle
	}

	textarea := widget.TextArea(widget.TextAreaOptions{
		Theme:             theme,
		Value:             body,
		Highlights:        highlights,
		InitialCursor:     initialCursor,
		Edit:              m.liveEdit,
		Gutter:            gutter,
		OnChange:          func(v string) tui.Msg { return editChangedMsg{value: v} },
		OnCursorChange:    func(offset int) tui.Msg { return cursorMovedMsg{offset: offset} },
		OnSelectionChange: func(start, end int, ok bool) tui.Msg { return selectionChangedMsg{start: start, end: end, ok: ok} },
		// A ReleaseKey distinct from plain Esc — see the input.KeyEvent
		// case in Update for why plain Esc must NOT be this widget's
		// configured release key.
		ReleaseKey: input.KeyEvent{Key: input.KeyEsc, Mod: input.ModCtrl},
		Frameless:  true,
		SoftWrap:   m.softWrap,
		TabWidth:   docTabWidth,
	}).Key(editKey{card.Span, m.jumpGen})
	// Keyed by the card's own Span, not m.cursor — TextArea's Value is
	// only applied at mount (tui's reconciler otherwise matches by tree
	// position alone, per docs/DESIGN.md §3.1, and this Node's tree
	// position never changes between cards), so without a distinguishing
	// key a cross-card jump (Ctrl+Up/Down, see jumpCard) would reuse the
	// previous card's retained widget instance and keep showing its
	// content. Keying by m.cursor's raw index isn't quite enough on its
	// own: jumpCard's abandon-during-forward-jump case (see its own doc
	// comment) can leave the cursor's *value* unchanged even though the
	// card actually shown there is now a different one — abandoning
	// removes a card ahead of it in the same slice, so whatever shifts
	// into m.cursor's old slot is new content at the same index. Span is
	// unique per currently-live card (the coverage invariant guarantees
	// no two cards overlap), so it changes exactly when the shown card
	// does, covering that case too. jumpGen is folded in on top of Span
	// for the one case Span alone can't distinguish: another file opened
	// (see openFile). Changes within the card shown — cut, paste, a
	// search match in the same card, a 9P write — don't remount; they
	// go through m.liveEdit (see liveEditCard), keeping undo history.
	help := m.statusBarNode(m.statusLine(fmt.Sprintf("%s%s  [%s]  —  esc: back to nav   ^up/^down: prev/next card   ^w: wrap   ^c/^x/^v: copy/cut/paste   ^s: save   ^q: quit", m.path, m.dirtyMark(), card.Kind)),
		m.helpStyle())

	return tui.Box(layout.Vertical,
		tui.Child(layout.Fill(1), textarea),
		tui.Child(layout.Length(1), help),
	)
}

// noteView renders the current card's .9an note full-screen, in place
// of its source body — the note-editing counterpart to editView, reusing
// the same TextArea widget and mode-swap shape rather than a new UI
// paradigm: 9ed already treats "leave Nav, edit one thing full-screen,
// Esc to return" as the one way to focus on something, and a note is no
// exception. No syntax highlighting or line-number gutter — both are
// about correlating with the source file's own structure, which a note,
// being about the card rather than part of it, has no need of.
func (m *model) noteView() tui.Node {
	theme := m.theme
	card := m.cards[m.cursor]
	body, _ := m.notesFile.Get(m.noteKind(m.cursor), card.Title)

	textarea := widget.TextArea(widget.TextAreaOptions{
		Theme:    theme,
		Value:    body,
		OnChange: func(v string) tui.Msg { return noteChangedMsg{value: v} },
		// Same reasoning as editView's TextArea: must not be plain Esc,
		// or the m.noteEditing case in Update never sees it.
		ReleaseKey: input.KeyEvent{Key: input.KeyEsc, Mod: input.ModCtrl},
		Frameless:  true,
		// Notes are always Markdown prose, whatever the file is, so
		// they always wrap rather than following m.softWrap.
		SoftWrap: true,
		TabWidth: docTabWidth,
	}).Key(card.Span)

	help := m.statusBarNode(m.statusLine(fmt.Sprintf("Note for: %s%s  —  esc: back   ^s: save", card.Title, m.dirtyMark())), m.helpStyle())

	return tui.Box(layout.Vertical,
		tui.Child(layout.Fill(1), textarea),
		tui.Child(layout.Length(1), help),
	)
}

// helpSection is one grouped block of the '?' help screen's content —
// a header naming the mode it documents, followed by that mode's own
// {keys, description} rows. Every other view's own status line only
// ever shows *its* mode's bindings (there's no room for more); this is
// the one place they're all gathered so a "what can I press right
// now" reflex works everywhere, not just in Nav.
type helpSection struct {
	header string
	rows   [][2]string
}

// helpSections is static — it documents 9ed's own key bindings, not
// anything about the currently open file or model state — so unlike
// every render-time slice elsewhere in this file (navView's titles,
// editView's highlights, ...) it's a package-level var built once,
// not recomputed per frame.
var helpSections = []helpSection{
	{"GLOBAL (any mode)", [][2]string{
		{"^s", "save (after \"file changed on disk\": overwrite it)"},
		{"^l", "reload the file from disk (needs a saved buffer, or a disk conflict)"},
		{"^q", "quit"},
	}},
	{"NAV (default view)", [][2]string{
		{"j/k, up/down", "previous / next card"},
		{"gg / G", "first / last card"},
		{"{n}G", "go to line n"},
		{"PgUp/PgDn", "scroll a page (outline: move a page of cards)"},
		{"wheel", "scroll (outline: move)"},
		{"v", "switch between document and outline view"},
		{"enter", "edit card"},
		{"o / O", "insert card below / above"},
		{"n", "edit note"},
		{"N", "orphaned notes: attach to this card / delete"},
		{"f", "toggle todo flag"},
		{"r", "toggle needs-review flag"},
		{"u", "revert card"},
		{"y", "copy card"},
		{"x", "cut card"},
		{"p / P", "paste card below / above"},
		{"/", "search"},
		{"b", "buffer picker"},
		{"l", "links in this card"},
		{"^o", "back to where a link was followed from"},
		{"t", "toggle theme"},
		{"w", "toggle line wrap"},
		{"q", "quit"},
		{"?", "toggle this help"},
	}},
	{"EDIT", [][2]string{
		{"esc", "back to nav"},
		{"^up / ^down", "prev / next card"},
		{"^n / ^p", "next / prev search match"},
		{"^o", "back to where a link was followed from"},
		{"^w", "toggle line wrap"},
		{"^c", "copy selection"},
		{"^x", "cut selection"},
		{"^v", "paste (replaces selection)"},
		{"^s", "save"},
	}},
	{"SEARCH (/)", [][2]string{
		{"(type)", "filter by title, or a pattern"},
		{"^r", "switch pattern / replacement field"},
		{"enter", "jump to match, or start replace"},
		{"esc", "cancel"},
	}},
	{"REPLACE (confirm walk)", [][2]string{
		{"y", "replace this match"},
		{"n", "skip this match"},
		{"a", "replace all remaining"},
		{"q / esc", "stop"},
	}},
	{"NOTE", [][2]string{
		{"esc", "back to nav"},
		{"^s", "save"},
	}},
	{"LINK PICKER (l)", [][2]string{
		{"j/k, up/down", "move"},
		{"enter", "follow, or jump to a card that mentions this one"},
		{"q", "back"},
	}},
	{"LINK FORMS (what 'l' finds)", [][2]string{
		{"path.go:42", "file at line 42"},
		{"path.go#name", "file at a card or heading"},
		{"path.go:Name", "file at the card named Name (after @see/ref:)"},
		{"[txt](#slug)", "heading or card in this file"},
		{"[txt](path.go)", "Markdown link; any form above works inside"},
		{"@see Name", "card named Name in this file (so does ref: Name)"},
		{"https://...", "URL: listed, never opened from 9ed"},
		{"bare paths", "path.go:42 / path.go#name count only if the file exists"},
		{"in code files", "only comments are scanned, never code or strings"},
		{"following", "opens in place (needs saved changes) or hands off to"},
		{"", "another 9ed that has the file open; ^o returns"},
		{"↩ mentioned in", "a card that mentions this one; enter jumps there"},
	}},
	{"ORPHANED NOTES (N)", [][2]string{
		{"j/k, up/down", "move"},
		{"enter", "attach to the current card"},
		{"d", "delete"},
		{"q", "back"},
	}},
	{"BUFFER PICKER (b)", [][2]string{
		{"j/k, up/down", "move"},
		{"enter", "inspect"},
		{"esc / q", "back"},
	}},
	{"BUFFER INSPECT", [][2]string{
		{"enter", "jump to line"},
		{"esc", "back"},
	}},
}

// helpLines flattens helpSections into one row per List item, a blank
// separator between sections, and reports which rows are section
// headers (for helpView's styling) — parallel slices rather than a
// single []struct so callers that only need the count (helpMsg's
// scroll-clamping in Update) don't pay for building styles they'll
// throw away.
func helpLines() []string {
	lines, _ := helpLinesAndHeaders()
	return lines
}

func helpLinesAndHeaders() (lines []string, isHeader []bool) {
	for i, sec := range helpSections {
		if i > 0 {
			lines = append(lines, "")
			isHeader = append(isHeader, false)
		}
		lines = append(lines, sec.header)
		isHeader = append(isHeader, true)
		for _, row := range sec.rows {
			lines = append(lines, fmt.Sprintf("  %-14s %s", row[0], row[1]))
			isHeader = append(isHeader, false)
		}
	}
	return lines, isHeader
}

// helpView renders the '?' full-screen keybinding reference — entered
// and left only from bare Nav mode (see the input.KeyEvent case in
// Update), so, like noteView/pickerView, it's a complete swap of
// navView rather than an overlay on top of it. A Frameless, read-only
// List (see helpEvent) rather than static Text: helpLines runs well
// past a typical terminal's height, and List's scroll-follows-cursor
// behavior is exactly what a long reference needs, for free.
func (m *model) helpView() tui.Node {
	theme := m.theme
	lines, isHeader := helpLinesAndHeaders()

	styles := make([]cell.Style, len(lines))
	for i, header := range isHeader {
		if header {
			styles[i] = cell.Style{Fg: theme.Accent}
		} else {
			styles[i] = theme.Text()
		}
	}

	list := widget.List(lines, m.helpCursor, widget.ListOptions{Theme: theme, RowStyles: styles, Frameless: true}, m.helpEvent)
	help := m.statusBarNode(m.statusLine("9ed keybindings  —  j/k: scroll   esc/q/?: close"), m.helpStyle())

	return tui.Box(layout.Vertical,
		tui.Child(layout.Fill(1), list),
		tui.Child(layout.Length(1), help),
	)
}

// helpEvent is helpView's List onEvent — read-only content, so unlike
// listEvent it only ever scrolls (helpMsg), never selects or edits
// anything.
func (m *model) helpEvent(e input.Event) tui.Msg {
	if me, ok := e.(input.MouseEvent); ok {
		switch me.Button {
		case input.MouseWheelUp:
			return helpUp
		case input.MouseWheelDown:
			return helpDown
		}
		return nil
	}
	ke, ok := e.(input.KeyEvent)
	if !ok {
		return nil
	}
	switch {
	case ke.Key == input.KeyUp || ke.Rune == 'k':
		return helpUp
	case ke.Key == input.KeyDown || ke.Rune == 'j':
		return helpDown
	case ke.Key == input.KeyPgUp:
		return helpPageUp
	case ke.Key == input.KeyPgDown:
		return helpPageDown
	}
	return nil
}

// listEvent is the List widget's onEvent for Nav mode. While searching
// (see search.go), every key means something different — all of
// j/k/g/G/o/O/digits become query text — so that case is split off into
// its own searchKeyEvent entirely, checked first.
func (m *model) listEvent(e input.Event) tui.Msg {
	if me, ok := e.(input.MouseEvent); ok {
		return m.listMouseEvent(me)
	}
	ke, ok := e.(input.KeyEvent)
	if !ok {
		return nil
	}
	if m.searching {
		return m.searchKeyEvent(ke)
	}
	switch {
	// Checked before everything else: a Ctrl+letter arrives as the bare
	// letter plus ModCtrl, so Ctrl+O would otherwise match 'o' below.
	case ke.Mod&input.ModCtrl != 0 && ke.Rune == 'o':
		return backLinkMsg{}
	// Any other Ctrl+letter is a global key Update handles (Ctrl+S,
	// Ctrl+L, ...) or nothing at all — never the bare letter's action
	// (Ctrl+N opening the note editor, Ctrl+P pasting a card).
	case ke.Mod&input.ModCtrl != 0 && ke.Rune != 0:
		return nil
	case ke.Key == input.KeyUp || ke.Rune == 'k':
		return navUp
	case ke.Key == input.KeyDown || ke.Rune == 'j':
		return navDown
	case ke.Key == input.KeyEnter:
		return enterEditMsg{}
	case ke.Rune == 'n':
		return editNoteMsg{}
	case ke.Rune == 'f':
		return toggleFlagMsg{flag: flagTodo}
	case ke.Rune == 'r':
		return toggleFlagMsg{flag: flagNeedsReview}
	case ke.Rune == 'u':
		return revertMsg{}
	case ke.Rune == 'y':
		return copyCardMsg{}
	case ke.Rune == 'x':
		return cutCardMsg{}
	case ke.Rune == 'p':
		return pasteBelow
	case ke.Rune == 'P':
		return pasteAbove
	case ke.Rune == 'b':
		return startBufferPickerMsg{}
	case ke.Rune == 'l':
		return startLinkPickerMsg{}
	case ke.Rune == 'N':
		return startOrphanPickerMsg{}
	case ke.Rune == 'o':
		return insertBelow
	case ke.Rune == 'O':
		return insertAbove
	case ke.Rune == '/':
		return startSearchMsg{}
	case ke.Rune >= '0' && ke.Rune <= '9':
		return navDigitMsg(ke.Rune)
	case ke.Rune == 'g':
		return navG
	case ke.Rune == 'G':
		return navLast
	case ke.Key == input.KeyPgUp:
		return navPageUp
	case ke.Key == input.KeyPgDown:
		return navPageDown
	}
	return nil
}

// listMouseEvent is listEvent's mouse half — a no-op while searching,
// same as the keyboard nav keys it mirrors. me.Y is already translated
// from a screen row into the clicked/scrolled-over item's index by
// widget.List.HandleEvent, though only clickCardMsg (left click) uses
// it; a wheel tick just moves the cursor by one, like j/k.
func (m *model) listMouseEvent(me input.MouseEvent) tui.Msg {
	if m.searching {
		return nil
	}
	switch me.Button {
	case input.MouseLeft:
		return clickCardMsg{idx: me.Y}
	case input.MouseWheelUp:
		return navUp
	case input.MouseWheelDown:
		return navDown
	}
	return nil
}

// cancelPendingNav resets pendingG and pendingCount — see navG's own
// case in Update for why this can't just happen unconditionally at the
// top of Update instead (the M10 double-dispatch bug).
func (m *model) cancelPendingNav() {
	m.pendingG = false
	m.pendingCount = ""
}
