package deck

import (
	"os"
	"path/filepath"
	"testing"
)

// segmenters is every Segmenter in the package, by fixture directory
// under testdata/. A new Segmenter is added here so the fuzz test
// covers it too.
var segmenters = map[string]Segmenter{
	"bash":       BashSegmenter{},
	"c":          CSegmenter{},
	"golang":     GoSegmenter{},
	"haskell":    HaskellSegmenter{},
	"kyu":        KyuSegmenter{},
	"markdown":   MarkdownSegmenter{},
	"plain":      PlainSegmenter{},
	"python":     PythonSegmenter{},
	"rust":       RustSegmenter{},
	"javascript": JSSegmenter{},
	"typescript": JSSegmenter{},
	"yaml":       YAMLSegmenter{},
	"toml":       TOMLSegmenter{},
}

// FuzzSegmentCoverage checks the invariant Save depends on, for every
// Segmenter and arbitrary input: the cards cover the source exactly, in
// order, with no gaps or overlaps, so concatenating them gives back the
// file byte for byte. Seeded with every fixture under testdata/, so
// `go test` alone runs each seed through every segmenter; `go test
// -fuzz=FuzzSegmentCoverage ./deck` explores from there.
func FuzzSegmentCoverage(f *testing.F) {
	for dir := range segmenters {
		files, _ := filepath.Glob(filepath.Join("testdata", dir, "*"))
		for _, file := range files {
			if src, err := os.ReadFile(file); err == nil {
				f.Add(src)
			}
		}
	}
	f.Add([]byte(""))
	f.Add([]byte("\n"))
	f.Add([]byte("\r\n\r\n"))
	f.Add([]byte("func"))
	f.Add([]byte("# a\n## b\n```\n# not\n```\n"))
	f.Add([]byte("# \x80\n"))

	f.Fuzz(func(t *testing.T, src []byte) {
		for name, seg := range segmenters {
			cards := seg.Segment(src)
			var joined []byte
			for _, c := range cards {
				if c.Span[0] < 0 || c.Span[1] > len(src) || c.Span[0] > c.Span[1] {
					t.Fatalf("%s: card %q has span %v outside a %d-byte source", name, c.Title, c.Span, len(src))
				}
				joined = append(joined, src[c.Span[0]:c.Span[1]]...)
			}
			if string(joined) != string(src) {
				t.Fatalf("%s: cards don't reassemble the source", name)
			}
			assertCoverage(t, src, cards)
			if refs := References(src, cards); refs != nil && len(refs) != len(cards) {
				t.Fatalf("%s: References returned %d entries for %d cards", name, len(refs), len(cards))
			}
		}
	})
}
