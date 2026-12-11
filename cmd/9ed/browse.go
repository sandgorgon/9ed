// Directory browsing: "files are cards of a directory" — one level up
// from the segmented-cards-of-a-file idea 9ed builds everything else
// on. Bare `9ed` or `9ed <directory>` (see run()) opens this instead of
// erroring with "usage: 9ed <file>".
//
// A small, separate tui.Model, not a mode folded into the main editor's
// model — that struct is deeply wired to "there is exactly one open
// file already" (path/src/cards/edited etc.), and directory state has
// nothing to do with any of it. runBrowse runs its own tui.App first;
// once a file is chosen (or the user quits without choosing), it
// returns and run() proceeds from there.
//
// The directory listed is a location (see paths.go), and so is every
// entry in it: a directory reached through the namespace lists through
// the namespace, an OS directory through the OS. Backspace goes up a
// level — to the OS root, or in the namespace to a top-level entry like
// /local or /p (the namespace root itself isn't a directory of files).

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sandgorgon/tui/cell"
	"github.com/sandgorgon/tui/input"
	"github.com/sandgorgon/tui/layout"
	"github.com/sandgorgon/tui/style"
	"github.com/sandgorgon/tui/tui"
	"github.com/sandgorgon/tui/widget"
)

// dirEntry is one entry of a fileSystem's ReadDir (see fsys.go), the
// same shape from 9sh's namespace or the OS.
type dirEntry struct {
	name  string
	isDir bool
}

// listDir lists dir's entries, directories first, then alphabetically
// within each group — the conventional file-picker order.
func listDir(dir location) ([]dirEntry, error) {
	entries, err := dir.fsys().ReadDir(dir.path)
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].isDir != entries[j].isDir {
			return entries[i].isDir
		}
		return entries[i].name < entries[j].name
	})
	return entries, nil
}

// browseResult is how browseModel hands its outcome back to runBrowse
// once tui.App.Run returns — App has no exported way to read back a
// Model's final state, so the model writes into this pointer itself
// (same goroutine, right before requesting Quit) instead.
type browseResult struct {
	loc    location
	chosen bool
}

// browseModel is the directory browser's own tui.Model.
type browseModel struct {
	cwd     location // the directory currently listed
	entries []dirEntry
	cursor  int
	err     string // last listing error, or the message run() opened with
	theme   style.Theme
	result  *browseResult
}

func newBrowseModel(dir location, result *browseResult) *browseModel {
	m := &browseModel{
		cwd:    dir,
		theme:  themeFor(style.DetectAppearance(os.Getenv)),
		result: result,
	}
	m.reload()
	return m
}

// reload re-lists m.cwd, resetting the cursor — called on construction
// and every move to another directory.
func (m *browseModel) reload() {
	entries, err := listDir(m.cwd)
	if err != nil {
		m.err = err.Error()
		m.entries = nil
		return
	}
	m.err = ""
	m.entries = entries
	m.cursor = 0
}

func (m *browseModel) Init() tui.Cmd { return nil }

// WindowTitle implements tui.WindowTitler, naming the directory being
// listed.
func (m *browseModel) WindowTitle() string {
	return "9ed: browsing " + strings.TrimSuffix(filepath.Base(m.cwd.path), "/") + "/"
}

type browseNavMsg int

const (
	browseUp browseNavMsg = iota
	browseDown
)

type browseEnterMsg struct{}

// browseParentMsg goes up to the parent directory.
type browseParentMsg struct{}

// listEvent is the List widget's onEvent — j/k and the arrow keys move,
// Enter opens the selected entry, Backspace/h/← go up a level. No
// typeahead filter, no insert/flag/note commands: this view only ever
// does one thing.
func (m *browseModel) listEvent(e input.Event) tui.Msg {
	ke, ok := e.(input.KeyEvent)
	if !ok {
		return nil
	}
	switch {
	case ke.Rune == 'k' || ke.Key == input.KeyUp:
		return browseUp
	case ke.Rune == 'j' || ke.Key == input.KeyDown:
		return browseDown
	case ke.Key == input.KeyEnter:
		return browseEnterMsg{}
	case ke.Rune == 'h' || ke.Key == input.KeyBackspace || ke.Key == input.KeyLeft:
		return browseParentMsg{}
	}
	return nil
}

func (m *browseModel) Update(msg tui.Msg) (tui.Model, tui.Cmd) {
	switch v := msg.(type) {
	case browseNavMsg:
		switch v {
		case browseUp:
			m.cursor = max(m.cursor-1, 0)
		case browseDown:
			m.cursor = min(m.cursor+1, max(len(m.entries)-1, 0))
		}

	case browseEnterMsg:
		if len(m.entries) == 0 {
			return m, nil
		}
		entry := m.entries[m.cursor]
		next := m.cwd.join(entry.name)
		if entry.isDir {
			m.cwd = next
			m.reload()
			return m, nil
		}
		m.result.loc = next
		m.result.chosen = true
		return m, tui.Quit()

	case browseParentMsg:
		if m.cwd.isTop() {
			return m, nil
		}
		from := filepath.Base(m.cwd.path)
		m.cwd = m.cwd.dir()
		m.reload()
		// Land on the directory just left, so up-then-down is a no-op.
		for i, e := range m.entries {
			if e.name == from {
				m.cursor = i
			}
		}

	case input.KeyEvent:
		if v.Mod&input.ModCtrl != 0 && v.Rune == 'q' {
			return m, tui.Quit()
		}
		if v.Rune == 'q' {
			return m, tui.Quit()
		}
	}
	return m, nil
}

// View renders the directory listing plus a one-line status/help bar.
// BaseColors: see model.BaseColors.
func (m *browseModel) BaseColors() (fg, bg cell.Color) {
	return m.theme.Foreground, m.theme.Background
}

func (m *browseModel) View() tui.Node {
	titles := make([]string, len(m.entries))
	for i, e := range m.entries {
		name := e.name
		if e.isDir {
			name += "/"
		}
		titles[i] = name
	}
	list := widget.List(titles, m.cursor, widget.ListOptions{Theme: m.theme, Frameless: true}, m.listEvent)

	keys := "j/k: move   enter: open   backspace: up   q: quit"
	status := fmt.Sprintf("%s  (%d entries)  —  %s", m.cwd, len(m.entries), keys)
	if m.err != "" {
		status = fmt.Sprintf("%s  —  error: %s   %s", m.cwd, m.err, keys)
	}
	help := widget.StatusBar([]widget.Segment{{Text: status, Style: m.theme.ChromeText()}}, nil, nil, cell.Style{Bg: m.theme.Border})

	return tui.Box(layout.Vertical,
		tui.Child(layout.Fill(1), list),
		tui.Child(layout.Length(1), help),
	)
}

// runBrowse runs the browser from dir in its own tui.App, showing msg
// (an error from an earlier attempt to open a file) until the next
// move. picked=false with a nil err means the user quit without
// choosing a file; a non-nil err means the browser itself failed.
func runBrowse(dir location, msg string) (loc location, picked bool, err error) {
	result := &browseResult{}
	m := newBrowseModel(dir, result)
	if msg != "" {
		m.err = msg
	}
	app := tui.NewApp(m, 80, 24)
	if err := app.Run(); err != nil {
		return location{}, false, err
	}
	return result.loc, result.chosen, nil
}
