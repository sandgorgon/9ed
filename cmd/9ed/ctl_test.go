package main

import (
	"strings"
	"testing"

	p9 "github.com/sandgorgon/9p"
	"github.com/sandgorgon/9p/client"
	"github.com/sandgorgon/tui/tui"
)

// runEventLoop runs m the way tui's runtime does, minus the terminal:
// every Cmd on its own goroutine, its Msg fed back to Update, a
// BatchMsg's Cmds each run in turn. Only this goroutine touches m.
func runEventLoop(t *testing.T, m *model) {
	t.Helper()
	msgs := make(chan tui.Msg, 16)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	run := func(c tui.Cmd) {
		if c == nil {
			return
		}
		go func() {
			if msg := c(); msg != nil {
				select {
				case msgs <- msg:
				case <-done:
				}
			}
		}()
	}
	go func() {
		run(m.Init())
		for {
			select {
			case <-done:
				return
			case msg := <-msgs:
				if b, ok := msg.(tui.BatchMsg); ok {
					for _, c := range b {
						run(c)
					}
					continue
				}
				_, cmd := m.Update(msg)
				run(cmd)
			}
		}
	}()
}

// ctlServer serves m's buffer over 9P with /ctl wired to a running
// event loop, the way run() does.
func ctlServer(t *testing.T, m *model) *client.Client {
	t.Helper()
	m.ctls = make(chan p9CtlMsg)
	m.gotos = make(chan p9GotoMsg)
	m.disk = statDisk(m.loc)
	m.publish()
	c := serveTestFS(t, &bufferFS{view: m.view, gotos: m.gotos, ctls: m.ctls})
	runEventLoop(t, m)
	return c
}

// writeCtl writes cmd to /ctl and returns Close's answer: the
// command's result.
func writeCtl(t *testing.T, c *client.Client, cmd string) error {
	t.Helper()
	f, err := c.Open("/ctl", p9.OWRITE)
	if err != nil {
		t.Fatalf("open /ctl: %v", err)
	}
	if _, err := f.Write([]byte(cmd + "\n")); err != nil {
		t.Fatalf("write /ctl: %v", err)
	}
	return f.Close()
}

// TestCtlSave: "save" writes the file before /ctl's Close returns, and
// /body showed the unsaved text before it.
func TestCtlSave(t *testing.T) {
	m, path := saveTestModel(t, "f.md", "# A\n\nalpha\n")
	m.setEdited(0, "# A\n\nfrom a script\n")
	c := ctlServer(t, m)

	if got := readFile(t, c, "/body"); got != "# A\n\nfrom a script\n" {
		t.Errorf("/body = %q, want the unsaved text", got)
	}
	if err := writeCtl(t, c, "save"); err != nil {
		t.Fatalf("save: %v", err)
	}
	if got := readString(t, path); got != "# A\n\nfrom a script\n" {
		t.Errorf("disk after save = %q", got)
	}
	if tag := readFile(t, c, "/tag"); strings.Contains(tag, "unsaved") {
		t.Errorf("/tag = %q after save, want it clean", tag)
	}
}

// TestCtlSaveRefusesDiskChange: "save" reports a file changed on disk
// instead of overwriting it; "save!" overwrites it.
func TestCtlSaveRefusesDiskChange(t *testing.T) {
	m, path := saveTestModel(t, "f.md", "# A\n\nalpha\n")
	c := ctlServer(t, m)
	changeOnDisk(t, path, "# A\n\nsomeone else's longer change\n")
	if err := writeCtl(t, c, "save"); err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("save over a changed file: err = %v, want the change reported", err)
	}
	if got := readString(t, path); !strings.Contains(got, "someone else") {
		t.Fatalf("disk = %q: overwritten by a plain save", got)
	}
	if err := writeCtl(t, c, "save!"); err != nil {
		t.Fatalf("save!: %v", err)
	}
	if got := readString(t, path); got != "# A\n\nalpha\n" {
		t.Errorf("disk after save! = %q, want the buffer's text", got)
	}
}

// TestCtlReload: "reload" is refused with unsaved edits and "reload!"
// drops them; both read the file from disk again.
func TestCtlReload(t *testing.T) {
	m, path := saveTestModel(t, "f.md", "# A\n\nalpha\n")
	m.setEdited(0, "# A\n\nmine\n")
	c := ctlServer(t, m)
	changeOnDisk(t, path, "# A\n\nfrom disk\n")

	if err := writeCtl(t, c, "reload"); err == nil || !strings.Contains(err.Error(), "unsaved") {
		t.Fatalf("reload with unsaved edits: err = %v, want a refusal", err)
	}
	if got := readFile(t, c, "/body"); got != "# A\n\nmine\n" {
		t.Fatalf("/body = %q after a refused reload, want the edit kept", got)
	}
	if err := writeCtl(t, c, "reload!"); err != nil {
		t.Fatalf("reload!: %v", err)
	}
	if got := readFile(t, c, "/body"); got != "# A\n\nfrom disk\n" {
		t.Errorf("/body = %q after reload!, want the disk's text", got)
	}
	if err := writeCtl(t, c, "reload"); err != nil {
		t.Errorf("reload of a clean buffer: %v", err)
	}
}

func TestCtlUnknownCommand(t *testing.T) {
	m, _ := saveTestModel(t, "f.md", "# A\n")
	c := ctlServer(t, m)
	if err := writeCtl(t, c, "frobnicate"); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Errorf("err = %v, want unknown command", err)
	}
}

// TestCtlSaveDuringSave: a /ctl save asked for while another save is
// writing is answered by the save queued behind it, which includes
// edits made since — not by the one already under way.
func TestCtlSaveDuringSave(t *testing.T) {
	m, path := saveTestModel(t, "f.md", "# A\n\nalpha\n")
	m.disk = statDisk(m.loc)
	m.setEdited(0, "# A\n\nfirst\n")
	first := m.requestSave()

	m.setEdited(0, "# A\n\nsecond\n")
	result := make(chan error, 1)
	if cmd := m.applyCtl(p9CtlMsg{gen: m.fileGen, cmd: "save", result: result}); cmd != nil {
		t.Fatal("a save was started while one is under way")
	}
	next := m.applySaveDone(first().(saveDoneMsg))
	select {
	case err := <-result:
		t.Fatalf("answered (%v) by the first save, which didn't include the edit", err)
	default:
	}
	if next == nil {
		t.Fatal("the queued save didn't start")
	}
	m.applySaveDone(next().(saveDoneMsg))
	if err := <-result; err != nil {
		t.Fatalf("queued save: %v", err)
	}
	if got := readString(t, path); got != "# A\n\nsecond\n" {
		t.Errorf("disk = %q, want the later edit", got)
	}
}
