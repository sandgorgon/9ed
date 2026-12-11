package main

import (
	"strings"
	"testing"

	"github.com/sandgorgon/9ed/deck"
	"github.com/sandgorgon/9ed/notes"
)

func TestLangExt(t *testing.T) {
	cases := []struct {
		path, src, want string
	}{
		{"deploy.sh", "", ".sh"},
		{"main.go", "#!/bin/bash\n", ".go"}, // a known extension wins
		{"/home/me/.bashrc", "alias ll='ls -l'\n", ".sh"},
		{"/home/me/.bash_profile", "", ".sh"},
		{"/home/me/.profile", "", ".sh"},
		{"/etc/profile", "", ".sh"},
		{"/etc/bash.bashrc", "", ".sh"},
		{"/usr/bin/tool", "#!/bin/sh\nexec x\n", ".sh"},
		{"bin/deploy", "#!/usr/bin/env bash\n", ".sh"},
		{"bin/deploy", "#!/usr/bin/env -S bash -e\n", ".sh"},
		{"bin/deploy", "#!/usr/bin/env LC_ALL=C dash\n", ".sh"},
		{"bin/deploy", "#! /bin/ksh\n", ".sh"},
		{"bin/tidy", "#!/usr/bin/env 9sh\n", ".ky"},
		{"bin/tool", "#!/usr/bin/env python3\n", ""}, // not a shell; no extension
		{"notes", "plain text\n", ""},
		{"profile", "", ""}, // only /etc/profile by that bare name
		{"README", "# !/bin/sh\n", ""},
	}
	for _, c := range cases {
		if got := langExt(c.path, []byte(c.src)); got != c.want {
			t.Errorf("langExt(%q, %q) = %q, want %q", c.path, c.src, got, c.want)
		}
	}
	if _, ok := segmenterFor("bin/deploy", []byte("#!/bin/bash\nf() {\n  :\n}\n")).(deck.BashSegmenter); !ok {
		t.Error("a #!/bin/bash script with no extension should split as Bash")
	}
}

// Every extension langExt treats as known has its own splitter.
func TestKnownExtsHaveSegmenters(t *testing.T) {
	for ext := range knownExt {
		if _, plain := segmenterFor("f"+ext, nil).(deck.PlainSegmenter); plain {
			t.Errorf("%s is in knownExt but segmenterFor gives the plain fallback", ext)
		}
	}
}

func TestSplitNoteNamesTheKyuParseError(t *testing.T) {
	open := func(path, src string) *model {
		b := []byte(src)
		seg := segmenterFor(path, b)
		return &model{path: path, src: b, seg: seg, cards: seg.Segment(b), notesFile: notes.New(), view: &bufferView{}}
	}
	m := open("tidy.ky", "a := 1\necho \"hi\"\nb := 2\n")
	if len(m.cards) != 1 {
		t.Fatalf("setup: want the one-card fallback, got %d cards", len(m.cards))
	}
	want := `kyu: line 2: echo is a function: write echo("hi") (shown as one card)`
	if got := m.splitNote(); got != want {
		t.Errorf("splitNote = %q, want %q", got, want)
	}
	if got := m.navStatusText(false); !strings.Contains(got, want) {
		t.Errorf("status line should carry it, got %q", got)
	}
	if got := open("ok.ky", "a := 1\nb := 2\n").splitNote(); got != "" {
		t.Errorf("a kyu file that parses: splitNote = %q", got)
	}
	if got := open("one.ky", "a := 1\n").splitNote(); got != "" {
		t.Errorf("a one-statement kyu file: splitNote = %q", got)
	}
	if got := open("notes.txt", "echo \"hi\"\n").splitNote(); got != "" {
		t.Errorf("not kyu: splitNote = %q", got)
	}
}
