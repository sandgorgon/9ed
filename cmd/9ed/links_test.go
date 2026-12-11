package main

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sandgorgon/9p/server"

	"github.com/sandgorgon/9ed/deck"
)

func TestLinkNamesFile(t *testing.T) {
	abs, _ := filepath.Abs("proj/deck/golang.go")
	tests := []struct {
		link string
		want bool
	}{
		{"golang.go", true},
		{"./golang.go", true},
		{"deck/golang.go", true},      // repo-root-relative suffix
		{"proj/deck/golang.go", true}, // longer suffix
		{abs, true},
		{"eck/golang.go", false}, // not a whole-component suffix
		{"other.go", false},
		{"../deck/golang.go", true}, // resolves back to the file
		{"../golang.go", false},
		{"~/golang.go", false},
		{"/golang.go", false},
	}
	file := resolveArg("proj/deck/golang.go")
	for _, tt := range tests {
		if got := linkNamesFile(tt.link, file); got != tt.want {
			t.Errorf("linkNamesFile(%q) = %v, want %v", tt.link, got, tt.want)
		}
	}

	if home, err := os.UserHomeDir(); err == nil {
		if !linkNamesFile("~/notes/x.md", location{path: filepath.Join(home, "notes", "x.md")}) {
			t.Error("~/notes/x.md doesn't name the file it expands to")
		}
	}
	// In the namespace: relative links match the same way, and an OS
	// file with the same path is a different file.
	nsFile := location{ns: true, path: "/p/deck/golang.go"}
	if !linkNamesFile("deck/golang.go", nsFile) || !linkNamesFile("golang.go", nsFile) {
		t.Error("relative links don't name a namespace file")
	}
	t.Setenv(nsSockEnv, "")
	if linkNamesFile("/p/deck/golang.go", nsFile) {
		t.Error("an OS path matched a namespace file with the same spelling")
	}
}

func newLinkTestModel() *model {
	src := []byte("package p\n\n" +
		"// Walrus follows Beta (@see Beta), see f.go:5, other.go:2,\n" +
		"// https://example.com/x and @see Missing, ghost.go:9, example.com:443,\n" +
		"// and [kept](gone.go:3) even though gone.go isn't there.\n" +
		"func Walrus() {}\n\n" +
		"func Beta() {}\n")
	cards := deck.GoSegmenter{}.Segment(src) // 0: preamble, 1: Walrus, 2: Beta
	return &model{loc: resolveArg("f.go"), path: "f.go", src: src, cards: cards, view: &bufferView{}, cursor: 1}
}

func TestLinkPicker(t *testing.T) {
	// other.go must really exist for its bare reference to count; the
	// ghost.go and example.com ones must be dropped as shape-only guesses.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "other.go"), []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	m := newLinkTestModel()
	m.path = filepath.Join(dir, "f.go")
	m.loc = resolveArg(m.path)
	m.Update(startLinkPickerMsg{})
	if !m.pickingLinks || len(m.linkList) != 6 {
		t.Fatalf("pickingLinks=%v links=%d, want true and 6: %+v", m.pickingLinks, len(m.linkList), m.linkList)
	}
	byText := map[string]linkEntry{}
	for _, e := range m.linkList {
		byText[e.link.Text] = e
	}
	for _, guess := range []string{"ghost.go:9", "example.com:443"} {
		if _, ok := byText[guess]; ok {
			t.Errorf("bare %q is listed, want it dropped (no such file)", guess)
		}
	}
	if _, ok := byText["[kept](gone.go:3)"]; !ok {
		t.Error("explicit Markdown link to a missing file was dropped, want it listed")
	}

	if e := byText["@see Beta"]; e.action != linkToCard || e.card != 2 {
		t.Errorf("@see Beta = %+v, want a jump to card 2", e)
	}
	if e := byText["f.go:5"]; e.action != linkToLine || e.line != 5 {
		t.Errorf("f.go:5 = %+v, want a jump to line 5 (it names the open file)", e)
	}
	if e := byText["other.go:2"]; e.action != linkToFile {
		t.Errorf("other.go:2 = %+v, want a cross-file link", e)
	}
	for _, text := range []string{"https://example.com/x", "@see Missing"} {
		if e := byText[text]; e.action != linkNoAction || e.note == "" {
			t.Errorf("%s = %+v, want unfollowable with a note", text, e)
		}
	}
}

func TestFollowLink(t *testing.T) {
	t.Run("an anchor moves the cursor and closes the picker", func(t *testing.T) {
		m := newLinkTestModel()
		m.pickingLinks = true
		m.linkList = []linkEntry{{action: linkToCard, card: 2}}
		m.followLink()
		if m.pickingLinks || m.cursor != 2 || m.editing {
			t.Errorf("pickingLinks=%v cursor=%d editing=%v, want false, 2, false", m.pickingLinks, m.cursor, m.editing)
		}
	})

	t.Run("a line opens the card containing it", func(t *testing.T) {
		m := newLinkTestModel()
		m.pickingLinks = true
		m.linkList = []linkEntry{{action: linkToLine, line: 8}}
		m.followLink()
		if m.pickingLinks || m.cursor != 2 || !m.editing {
			t.Errorf("pickingLinks=%v cursor=%d editing=%v, want false, 2 (Beta), true", m.pickingLinks, m.cursor, m.editing)
		}
	})

	t.Run("an unfollowable link stays open and says why", func(t *testing.T) {
		m := newLinkTestModel()
		m.pickingLinks = true
		m.linkList = []linkEntry{{action: linkNoAction, note: "another file"}}
		m.followLink()
		if !m.pickingLinks || m.linkStatus != "another file" || m.cursor != 1 {
			t.Errorf("pickingLinks=%v status=%q cursor=%d, want open, the note, unmoved", m.pickingLinks, m.linkStatus, m.cursor)
		}
	})
}

func TestLinkPickerSeesUnsavedEdits(t *testing.T) {
	m := newLinkTestModel()
	m.setEdited(2, "// @see Walrus\nfunc Beta() {}\n")
	m.cursor = 2
	m.Update(startLinkPickerMsg{})
	var own []linkEntry
	for _, e := range m.linkList {
		if !e.refBy {
			own = append(own, e)
		}
	}
	if len(own) != 1 || own[0].card != 1 {
		t.Errorf("links = %+v, want one link to card 1 from the unsaved edit", own)
	}
}

// writeTree creates files (name -> content) under a fresh temp dir and
// returns the dir.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// openTestModel builds a model for dir/rel the way run() would.
func openTestModel(t *testing.T, dir, rel string) *model {
	t.Helper()
	withRuntimeDir(t) // never see a real running 9ed's discovery files
	path := filepath.Join(dir, rel)
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	seg := segmenterFor(path, nil)
	m := newModel(path, src, seg, seg.Segment(src), nil, nil)
	m.cursor = 1
	return m
}

func followFirst(m *model, want linkAction) {
	m.Update(startLinkPickerMsg{})
	for i, e := range m.linkList {
		if e.action == want {
			m.linkCursor = i
			break
		}
	}
	m.followLink()
}

func TestCrossFileLink(t *testing.T) {
	files := map[string]string{
		"a/cmd/main.go":     "package main\n\n// see deck/g.go:5 and @see lib.go:Beta\nfunc Main() {}\n",
		"a/deck/g.go":       "package deck\n\nfunc One() {}\n\nfunc Two() {}\n\nfunc Three() {}\n",
		"a/cmd/lib.go":      "package main\n\nfunc Alpha() {}\n\nfunc Beta() {}\n",
		"a/cmd/main.go.9an": "",
	}
	delete(files, "a/cmd/main.go.9an")

	t.Run("opens a repo-root-relative path in place, at the line, and Ctrl+O returns", func(t *testing.T) {
		dir := writeTree(t, files)
		m := openTestModel(t, dir, "a/cmd/main.go")
		origPath := m.path

		m.Update(startLinkPickerMsg{})
		for i, e := range m.linkList {
			if e.link.Text == "deck/g.go:5" {
				m.linkCursor = i
			}
		}
		m.followLink()

		if m.pickingLinks || m.path != filepath.Join(dir, "a/deck/g.go") {
			t.Fatalf("pickingLinks=%v path=%q, want closed picker on deck/g.go (status %q)", m.pickingLinks, m.path, m.linkStatus)
		}
		if got := m.cursor; m.cards[got].Name != "Two" {
			t.Errorf("landed on card %q, want Two (line 5)", m.cards[got].Name)
		}
		if len(m.backStack) != 1 {
			t.Fatalf("backStack = %+v, want one frame", m.backStack)
		}

		m.editing = false
		m.goBack()
		if m.path != origPath || m.cursor != 1 || len(m.backStack) != 0 {
			t.Errorf("after back: path=%q cursor=%d stack=%d, want %q, 1, 0", m.path, m.cursor, len(m.backStack), origPath)
		}
	})

	t.Run("lands on a named card via file:Name", func(t *testing.T) {
		dir := writeTree(t, files)
		m := openTestModel(t, dir, "a/cmd/main.go")
		m.Update(startLinkPickerMsg{})
		for i, e := range m.linkList {
			if e.link.Text == "@see lib.go:Beta" {
				m.linkCursor = i
			}
		}
		m.followLink()
		if m.path != filepath.Join(dir, "a/cmd/lib.go") || m.cards[m.cursor].Name != "Beta" {
			t.Errorf("path=%q card=%q, want lib.go on Beta (status %q)", m.path, m.cards[m.cursor].Name, m.linkStatus)
		}
	})

	t.Run("refused while there are unsaved changes", func(t *testing.T) {
		dir := writeTree(t, files)
		m := openTestModel(t, dir, "a/cmd/main.go")
		orig := m.path
		m.setEdited(1, "// see deck/g.go:5\nfunc Main() {}\n")
		followFirst(m, linkToFile)
		if m.path != orig || !m.pickingLinks || m.linkStatus == "" || len(m.backStack) != 0 {
			t.Errorf("path=%q picking=%v status=%q stack=%d, want unchanged, open, a message, empty", m.path, m.pickingLinks, m.linkStatus, len(m.backStack))
		}
	})

	t.Run("a missing file or card leaves everything as it was", func(t *testing.T) {
		dir := writeTree(t, map[string]string{
			"main.go": "package p\n\n// see nope.go:1, @see lib.go:Missing\nfunc F() {}\n",
			"lib.go":  "package p\n\nfunc Alpha() {}\n",
		})
		m := openTestModel(t, dir, "main.go")
		orig := m.path
		m.Update(startLinkPickerMsg{})
		for i := range m.linkList {
			m.linkCursor = i
			m.followLink()
			if m.path != orig || !m.pickingLinks || m.linkStatus == "" || len(m.backStack) != 0 {
				t.Errorf("%s: path=%q picking=%v status=%q stack=%d", m.linkList[i].link.Text, m.path, m.pickingLinks, m.linkStatus, len(m.backStack))
			}
			m.linkStatus = ""
		}
	})

	t.Run("openFile resets per-file state but keeps the register", func(t *testing.T) {
		dir := writeTree(t, files)
		m := openTestModel(t, dir, "a/cmd/main.go")
		m.register = "yanked"
		m.activeSearch, m.cursorPos = "x", map[int]int{1: 3}
		followFirst(m, linkToFile)
		if m.activeSearch != "" || m.cursorPos != nil || m.edited != nil {
			t.Errorf("stale per-file state: search=%q cursorPos=%v edited=%v", m.activeSearch, m.cursorPos, m.edited)
		}
		if m.register != "yanked" {
			t.Errorf("register = %q, want it kept across files", m.register)
		}
	})

	t.Run("back with an empty stack is a notice, not a change", func(t *testing.T) {
		dir := writeTree(t, files)
		m := openTestModel(t, dir, "a/cmd/main.go")
		orig := m.path
		m.goBack()
		if m.path != orig || m.notice == "" {
			t.Errorf("path=%q notice=%q, want unchanged with a notice", m.path, m.notice)
		}
	})
}

// startPeer stands in for another running 9ed that has path open: a
// real 9P server on <runtimeDir>/<pid>.sock plus its discovery file.
// Returns the channel its /goto lines arrive on. pid is fake — nothing
// checks liveness beyond dialing the socket.
// peerViews is each startPeer peer's buffer, by pid, for peerSwitchTo.
var peerViews = map[int]*bufferView{}

// peerSwitchTo makes peer pid's buffer have path open instead, as
// following a link there would — without updating its discovery file.
func peerSwitchTo(t *testing.T, pid int, path string) {
	t.Helper()
	peerViews[pid].publishFile(resolveArg(path), 1, path, nil, nil, nil)
}

func startPeer(t *testing.T, pid int, path, ns string) <-chan int {
	t.Helper()
	// A Unix socket path is capped near 108 bytes, which t.TempDir()
	// under a long subtest name exceeds — so use a short runtime dir.
	short, err := os.MkdirTemp("", "h")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(short) })
	t.Setenv("XDG_RUNTIME_DIR", short)
	dir := runtimeDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(dir, strconv.Itoa(pid)+".sock"))
	if err != nil {
		t.Fatal(err)
	}
	gotos := make(chan p9GotoMsg)
	view := &bufferView{}
	view.publishFile(resolveArg(path), 0, path, nil, nil, nil)
	peerViews[pid] = view
	t.Cleanup(func() { delete(peerViews, pid) })
	srv := &server.Server{FS: &bufferFS{view: view, gotos: gotos}}
	go srv.Serve(l)
	t.Cleanup(func() { l.Close() })
	// Not writeDiscovery: that also drops a placeholder .sock file,
	// which would clobber the real listener's socket.
	if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(pid)), []byte(path+"\n"+nsLine(ns)), 0o600); err != nil {
		t.Fatal(err)
	}
	return runP9GotoConsumer(t, gotos)
}

func TestHandoffToOpenInstance(t *testing.T) {
	files := map[string]string{
		"main.go": "package main\n\n// see lib.go:4 and @see lib.go:Beta\nfunc Main() {}\n",
		"lib.go":  "package main\n\nfunc Alpha() {}\n\nfunc Beta() {}\n",
	}
	pick := func(m *model, text string) {
		m.Update(startLinkPickerMsg{})
		for i, e := range m.linkList {
			if e.link.Text == text {
				m.linkCursor = i
			}
		}
	}

	t.Run("hands a file:line link to the instance that has it open", func(t *testing.T) {
		dir := writeTree(t, files)
		m := openTestModel(t, dir, "main.go")
		orig := m.path
		got := startPeer(t, 424242, filepath.Join(dir, "lib.go"), "")

		pick(m, "lib.go:4")
		cmd := m.followLink()
		if cmd == nil {
			t.Fatalf("followLink returned no Cmd, want a hand-off (status %q)", m.linkStatus)
		}
		msg, ok := cmd().(linkHandoffMsg)
		if !ok || msg.err != nil {
			t.Fatalf("hand-off result = %#v, want success", msg)
		}
		if line := <-got; line != 4 {
			t.Errorf("peer /goto got line %d, want 4", line)
		}

		m.finishHandoff(msg)
		if m.path != orig || len(m.backStack) != 0 || m.pickingLinks || m.notice == "" {
			t.Errorf("path=%q stack=%d picking=%v notice=%q, want unchanged file, no frame, closed picker, a notice", m.path, len(m.backStack), m.pickingLinks, m.notice)
		}
	})

	t.Run("a card link becomes the card's first line, and unsaved changes don't block it", func(t *testing.T) {
		dir := writeTree(t, files)
		m := openTestModel(t, dir, "main.go")
		got := startPeer(t, 424242, filepath.Join(dir, "lib.go"), "")

		m.setEdited(1, "// see lib.go:4 and @see lib.go:Beta\nfunc Main() {}\n")
		pick(m, "@see lib.go:Beta")
		cmd := m.followLink()
		if cmd == nil {
			t.Fatalf("no hand-off Cmd, status %q", m.linkStatus)
		}
		cmd()
		if line := <-got; line != 5 {
			t.Errorf("peer /goto got line %d, want 5 (func Beta)", line)
		}
		if !m.hasUnsavedChanges() {
			t.Error("hand-off discarded this instance's unsaved edit")
		}
	})

	t.Run("an unreachable peer falls back to opening in place", func(t *testing.T) {
		dir := writeTree(t, files)
		m := openTestModel(t, dir, "main.go")
		writeDiscovery(t, runtimeDir(), 424243, filepath.Join(dir, "lib.go")) // no socket behind it

		pick(m, "lib.go:4")
		cmd := m.followLink()
		if cmd == nil {
			t.Fatalf("no hand-off Cmd, status %q", m.linkStatus)
		}
		msg := cmd().(linkHandoffMsg)
		if msg.err == nil {
			t.Fatal("hand-off to a socketless peer succeeded, want an error")
		}
		m.finishHandoff(msg)
		if m.path != filepath.Join(dir, "lib.go") || len(m.backStack) != 1 || m.notice == "" {
			t.Errorf("path=%q stack=%d notice=%q, want lib.go opened here with a frame and a notice", m.path, len(m.backStack), m.notice)
		}
	})

	t.Run("a relative advertised path is never matched", func(t *testing.T) {
		dir := writeTree(t, files)
		m := openTestModel(t, dir, "main.go")
		writeDiscovery(t, runtimeDir(), 424244, "lib.go")
		if pid, ok := findOpenBuffer(resolveArg(filepath.Join(dir, "lib.go"))); ok {
			t.Errorf("findOpenBuffer matched pid %d on a relative path", pid)
		}
		_ = m
	})
}

func TestLocateLinkFileSkipsDirectories(t *testing.T) {
	parent := t.TempDir()
	cwd := filepath.Join(parent, "local")
	for name, content := range map[string]string{
		"pkg/main.go": "package pkg\n",
		"pkg/util.go": "package pkg\n",
		"top.md":      "# top\n",
		"util/keep":   "x", // makes "util" a directory
	} {
		p := filepath.Join(cwd, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(cwd)
	startTestNamespace(t, parent)
	m := &model{loc: resolveArg("pkg/main.go")}

	if l, err := m.locateLinkFile("util.go"); err != nil || l != (location{path: filepath.Join(cwd, "pkg/util.go")}) {
		t.Errorf("util.go = (%v, %v), want pkg/util.go on the OS", l, err)
	}
	if l, err := m.locateLinkFile("top.md"); err != nil || l.path != filepath.Join(cwd, "top.md") {
		t.Errorf("top.md = (%v, %v), want top.md, found by climbing", l, err)
	}
	// "util" names a directory one level up; it must not open as a file.
	if l, err := m.locateLinkFile("util"); err == nil {
		t.Errorf("util = %v, want not-found: it's a directory", l)
	}
}

// TestLocateLinkFileInNamespace: in a file opened from the namespace, a
// relative link resolves in the namespace, and the ancestor walk stops
// at the top-level entry.
func TestLocateLinkFileInNamespace(t *testing.T) {
	parent := writeTree(t, map[string]string{
		"local/docs/a.md": "# a\n",
		"local/b.md":      "# b\n",
		"c.md":            "# c\n", // at the namespace root: above /local
	})
	startTestNamespace(t, parent)
	m := &model{loc: location{ns: true, path: "/local/docs/a.md"}}

	if l, err := m.locateLinkFile("b.md"); err != nil || l != (location{ns: true, path: "/local/b.md"}) {
		t.Errorf("b.md = (%v, %v), want /local/b.md in the namespace", l, err)
	}
	if l, err := m.locateLinkFile("c.md"); err == nil {
		t.Errorf("c.md = %v, want not found: the walk stops at /local", l)
	}
}

// TestLocateLinkFileReportsRealErrors: a candidate that exists but
// can't be checked is reported, not passed off as "not found".
func TestLocateLinkFileReportsRealErrors(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := writeTree(t, map[string]string{"main.go": "package p\n", "locked/x.go": "package x\n"})
	if err := os.Chmod(filepath.Join(dir, "locked"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(dir, "locked"), 0o755) })
	m := &model{loc: location{path: filepath.Join(dir, "main.go")}}
	if _, err := m.locateLinkFile("locked/x.go"); err == nil || strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v, want the permission error", err)
	}
}

// nsLine is a discovery file's optional second line.
func nsLine(ns string) string {
	if ns == "" {
		return ""
	}
	return ns + "\n"
}

func writePeerFile(t *testing.T, pid int, content string) {
	t.Helper()
	dir := runtimeDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(pid)), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoveryNamespaceIdentity(t *testing.T) {
	t.Run("a discovery file carries the namespace only for a namespace file", func(t *testing.T) {
		t.Setenv(nsSockEnv, "/tmp/9sh-1.sock")
		if got, want := discoveryContent(location{path: "/w/x.go"}), "/w/x.go\n"; got != want {
			t.Errorf("OS file: %q, want the single path line %q", got, want)
		}
		if got, want := discoveryContent(location{ns: true, path: "/p/x.go"}), "/p/x.go\n/tmp/9sh-1.sock\n"; got != want {
			t.Errorf("namespace file: %q, want the path plus the socket %q", got, want)
		}
	})

	t.Run("discoverBuffers reads both formats", func(t *testing.T) {
		withRuntimeDir(t)
		writePeerFile(t, 101, "/a.go\n")
		writePeerFile(t, 102, "/b.go\n/tmp/9sh-1.sock\n")
		got := map[int]discoveredBuffer{}
		for _, b := range discoverBuffers(1) {
			got[b.pid] = b
		}
		if b := got[101]; b.path != "/a.go" || b.ns != "" {
			t.Errorf("old format = %+v, want path /a.go, no ns", b)
		}
		if b := got[102]; b.path != "/b.go" || b.ns != "/tmp/9sh-1.sock" {
			t.Errorf("new format = %+v, want path /b.go and its ns", b)
		}
	})

	const mine = "/tmp/9sh-mine.sock"
	osFile := location{path: "/w/x.go"}
	nsFile := location{ns: true, path: "/p/x.go"}
	tests := []struct {
		name     string
		ourNS    string
		peerFile string
		target   location
		want     bool
	}{
		{"OS file, same path", "", "/w/x.go\n", osFile, true},
		{"OS file, relative peer path never matches", "", "x.go\n", location{path: "x.go"}, false},
		{"OS file, matched across 9sh sessions", mine, "/w/x.go\n", osFile, true},
		{"OS file vs a peer's namespace file of the same spelling", "", "/w/x.go\n" + mine + "\n", osFile, false},
		{"namespace file, same namespace and path", mine, "/p/x.go\n" + mine + "\n", nsFile, true},
		{"namespace file, a different namespace", mine, "/p/x.go\n/tmp/9sh-other.sock\n", nsFile, false},
		{"namespace file, a peer's OS file of the same spelling", mine, "/p/x.go\n", nsFile, false},
		{"namespace file with no namespace of our own", "", "/p/x.go\n" + mine + "\n", nsFile, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withRuntimeDir(t)
			t.Setenv(nsSockEnv, tt.ourNS)
			writePeerFile(t, 777, tt.peerFile)
			pid, ok := findOpenBuffer(tt.target)
			if ok != tt.want || (ok && pid != 777) {
				t.Errorf("findOpenBuffer(%+v) = (%d, %v), want match=%v", tt.target, pid, ok, tt.want)
			}
		})
	}
}

// TestHandoffUnderNS drives the whole link follow under a real
// namespace server, from a file opened by its namespace path: the link
// resolves in the namespace, and only an instance in the same namespace
// gets the hand-off.
func TestHandoffUnderNS(t *testing.T) {
	parent := t.TempDir()
	cwd := filepath.Join(parent, "local")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(cwd, "main.go"), []byte("package main\n\n// see lib.go:4\nfunc Main() {}\n"), 0o644)
	os.WriteFile(filepath.Join(cwd, "lib.go"), []byte("package main\n\nfunc A() {}\n\nfunc B() {}\n"), 0o644)
	startTestNamespace(t, parent)
	ns := os.Getenv(nsSockEnv)

	newModelNS := func() *model {
		loc := resolveArg("/local/main.go")
		if !loc.ns {
			t.Fatalf("/local/main.go resolved to %+v, want a namespace file", loc)
		}
		src, err := loc.fsys().ReadFile(loc.path)
		if err != nil {
			t.Fatal(err)
		}
		seg := segmenterFor(loc.path, nil)
		m := newModel(loc.String(), src, seg, seg.Segment(src), nil, nil)
		m.cursor = 1
		m.Update(startLinkPickerMsg{})
		if len(m.linkList) != 1 || m.linkList[0].action != linkToFile {
			t.Fatalf("linkList = %+v, want one cross-file link", m.linkList)
		}
		return m
	}

	t.Run("same namespace: handed off", func(t *testing.T) {
		m := newModelNS()
		got := startPeer(t, 424250, "/local/lib.go", ns)
		cmd := m.followLink()
		if cmd == nil {
			t.Fatalf("no hand-off Cmd, status %q", m.linkStatus)
		}
		if msg := cmd().(linkHandoffMsg); msg.err != nil {
			t.Fatalf("hand-off failed: %v", msg.err)
		}
		if line := <-got; line != 4 {
			t.Errorf("peer got line %d, want 4", line)
		}
		if m.path != "/local/main.go" {
			t.Errorf("path = %q, want unchanged", m.path)
		}
	})

	t.Run("another session's namespace: not handed off, opened here", func(t *testing.T) {
		m := newModelNS()
		got := startPeer(t, 424251, "/local/lib.go", "/tmp/9sh-someone-else.sock")
		if cmd := m.followLink(); cmd != nil {
			t.Fatalf("got a hand-off Cmd to a peer in another namespace")
		}
		select {
		case line := <-got:
			t.Errorf("the other session's instance was plumbed (line %d)", line)
		default:
		}
		if m.loc != (location{ns: true, path: "/local/lib.go"}) || len(m.backStack) != 1 {
			t.Errorf("loc=%+v stack=%d, want /local/lib.go opened in place", m.loc, len(m.backStack))
		}
	})
}

// TestHandoffSendsPath: the hand-off names the file, so a peer that has
// since switched files refuses the jump instead of jumping in the
// wrong one, and the link is opened here instead.
func TestHandoffSendsPath(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"main.go": "package main\n\n// see lib.go:4\nfunc Main() {}\n",
		"lib.go":  "package main\n\nfunc A() {}\n\nfunc B() {}\n",
	})
	m := openTestModel(t, dir, "main.go")
	// The discovery file still says lib.go, but the peer has moved on.
	got := startPeer(t, 424260, filepath.Join(dir, "lib.go"), "")
	m.Update(startLinkPickerMsg{})
	cmd := m.followLink()
	if cmd == nil {
		t.Fatalf("no hand-off Cmd, status %q", m.linkStatus)
	}
	// Repoint the peer's buffer at another file before the request lands.
	peerSwitchTo(t, 424260, filepath.Join(dir, "other.go"))
	msg := cmd().(linkHandoffMsg)
	if msg.err == nil {
		t.Fatal("a peer with another file open accepted the jump")
	}
	select {
	case line := <-got:
		t.Errorf("the peer jumped to line %d in the wrong file", line)
	default:
	}
	m.finishHandoff(msg)
	if m.loc.path != filepath.Join(dir, "lib.go") {
		t.Errorf("loc = %+v, want lib.go opened here after the refusal", m.loc)
	}
}

// TestHandoffReplyAfterMovingOn: a hand-off that fails after the user
// has left the picker doesn't open the file out from under them, and a
// second Enter while one is pending sends nothing.
func TestHandoffReplyAfterMovingOn(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"main.go": "package main\n\n// see lib.go:4\nfunc Main() {}\n",
		"lib.go":  "package main\n\nfunc A() {}\n\nfunc B() {}\n",
	})
	m := openTestModel(t, dir, "main.go")
	writeDiscovery(t, runtimeDir(), 424270, filepath.Join(dir, "lib.go")) // no socket: the hand-off fails
	m.Update(startLinkPickerMsg{})
	cmd := m.followLink()
	if cmd == nil {
		t.Fatalf("no hand-off Cmd, status %q", m.linkStatus)
	}
	if again := m.followLink(); again != nil {
		t.Error("a second Enter sent a second hand-off")
	}
	m.Update(linkPickerBackMsg{}) // the user leaves the picker
	m.finishHandoff(cmd().(linkHandoffMsg))
	if m.loc.path != filepath.Join(dir, "main.go") || m.notice == "" {
		t.Errorf("loc=%+v notice=%q, want main.go kept and a notice", m.loc, m.notice)
	}
	if m.handoffPending {
		t.Error("still pending after the reply")
	}
}

// TestHelpLinkFormsAreRecognized keeps the help screen's LINK FORMS
// examples honest: each syntax-shaped example it shows must actually
// scan as a link in a Markdown file.
func TestHelpLinkFormsAreRecognized(t *testing.T) {
	found := false
	for _, l := range helpLines() {
		if strings.HasPrefix(l, "LINK FORMS") {
			found = true
		}
	}
	if !found {
		t.Fatal("help screen has no LINK FORMS section")
	}
	for _, ex := range []string{"path.go:42", "path.go#name", "[txt](#slug)", "[txt](path.go)", "@see Name", "ref: Name", "https://example.com"} {
		src := []byte(ex + "\n")
		cards := []deck.Card{{Span: [2]int{0, len(src)}}}
		if got := deck.Links(src, cards, ".md")[0]; len(got) != 1 {
			t.Errorf("%q: got %d links, want 1", ex, len(got))
		}
	}
}

func TestLinkHint(t *testing.T) {
	m := &model{}
	tests := []struct {
		e    linkEntry
		want string
	}{
		{linkEntry{action: linkToCard}, "jumps to that card"},
		{linkEntry{action: linkToLine}, "jumps to that line"},
		{linkEntry{action: linkToFile}, "opens that file"},
		{linkEntry{link: deck.Link{URL: "https://x.y"}, note: "external URL"}, "doesn't open"},
		{linkEntry{note: `no card named "x" in this file`}, "can't be followed"},
	}
	for _, tt := range tests {
		if got := m.linkHint(tt.e); !strings.Contains(got, tt.want) {
			t.Errorf("linkHint(%+v) = %q, want it to contain %q", tt.e, got, tt.want)
		}
	}
}
