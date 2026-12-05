package deck

import (
	"os"
	"strings"
	"testing"
)

// TestLineSegmentersGolden runs each line-based segmenter over its
// fixture, which is built to include the traps each one handles: items
// inside multi-line strings and comments, attached comments and
// decorators, merged runs, and closing lines at column 0.
func TestLineSegmentersGolden(t *testing.T) {
	cases := []struct {
		name, file string
		seg        Segmenter
	}{
		{"python_sample", "testdata/python/sample.py", PythonSegmenter{}},
		{"rust_sample", "testdata/rust/sample.rs", RustSegmenter{}},
		{"javascript_sample", "testdata/javascript/sample.js", JSSegmenter{}},
		{"typescript_sample", "testdata/typescript/sample.ts", JSSegmenter{}},
		{"yaml_sample", "testdata/yaml/sample.yaml", YAMLSegmenter{}},
		{"toml_sample", "testdata/toml/sample.toml", TOMLSegmenter{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src, err := os.ReadFile(c.file)
			if err != nil {
				t.Fatal(err)
			}
			cards := c.seg.Segment(src)
			assertCoverage(t, src, cards)
			golden(t, c.name, cards)
		})
	}
}

// TestShortStatementsMerge: one-line statements in a row are one card,
// but a statement spanning several lines gets its own, and imports
// always merge.
func TestShortStatementsMerge(t *testing.T) {
	src := []byte("import a\nimport (\n  b,\n)\nimport c\nX = 1\nY = 2\nZ = f(\n  3,\n)\nW = 4\nrun()\nsetup({\n  a: 1,\n})\n")
	var kinds []string
	for _, c := range (PythonSegmenter{}).Segment(src) {
		kinds = append(kinds, c.Kind+":"+c.Title)
	}
	want := []string{"import:import a", "var:X = 1", "var:Z = f(", "var:W = 4", "stmt:run()", "stmt:setup({"}
	if strings.Join(kinds, "|") != strings.Join(want, "|") {
		t.Errorf("cards = %q, want %q", kinds, want)
	}
}
