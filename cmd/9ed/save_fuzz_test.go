package main

import (
	"bytes"
	"testing"
)

// segmenterExts names one file extension per segmenter segmenterFor
// picks, so the save fuzz test runs the input through each of them.
var segmenterExts = []string{".go", ".md", ".sh", ".c", ".hs", ".kyu", ".txt", ".py", ".rs", ".ts", ".yaml", ".toml"}

// FuzzSaveRoundTrip checks that saving a file nobody edited writes back
// exactly the bytes that were read, for every segmenter, and that
// "editing" every card to its own text changes nothing either.
// reassemble adds a '\n' after an edited card that lost its last one,
// so this also checks no segmenter ends a card mid-line, where that
// newline would be added to an untouched file.
func FuzzSaveRoundTrip(f *testing.F) {
	f.Add([]byte("package p\n\nfunc A() {}\n\nfunc B() {}"))
	f.Add([]byte("# a\ntext\n## b\nmore"))
	f.Add([]byte("f() {\n  :\n}\ng() { :; }"))
	f.Add([]byte("int main(void) { return 0; }\r\n"))
	f.Add([]byte("module M where\nf = 1\ng = 2"))
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, src []byte) {
		for _, ext := range segmenterExts {
			seg := segmenterFor("f"+ext, nil)
			m := newModel("f"+ext, src, seg, seg.Segment(src), nil, nil)
			if got := m.reassemble(); !bytes.Equal(got, src) {
				t.Fatalf("%s: unedited save wrote %q, want %q", ext, got, src)
			}
			for i, c := range m.cards {
				m.setEdited(i, string(src[c.Span[0]:c.Span[1]]))
			}
			if got := m.reassemble(); !bytes.Equal(got, src) {
				t.Fatalf("%s: re-entering every card's own text saved %q, want %q", ext, got, src)
			}
		}
	})
}
