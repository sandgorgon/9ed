package deck

import "bytes"

// PythonSegmenter segments Python source into one card per top-level
// `def`, `async def` and `class` (with the decorators and comments
// directly above it), an `if __name__ == "__main__":` block, and runs of
// imports, of top-level assignments, and of other top-level statements.
// A leading docstring or comment is the preamble. Triple-quoted strings
// are tracked so a `def` at the start of a line inside one isn't taken
// for a real one; see lineSegment for the rest of the rules.
type PythonSegmenter struct{}

func (PythonSegmenter) Segment(src []byte) []Card { return lineSegment(src, pythonLang) }

var pythonLang = lineLang{
	item:       pythonItem,
	other:      "stmt",
	attach:     func(line []byte) bool { return line[0] == '#' || line[0] == '@' },
	merge:      map[string]bool{"import": true},
	mergeShort: map[string]bool{"var": true, "stmt": true},
	scan:       pythonScan,
}

func pythonItem(line []byte) (kind, name string, ok bool) {
	switch {
	case hasWordPrefix(line, "def"):
		return "func", identAt(line, 3), true
	case hasWordPrefix(line, "async"):
		rest := bytes.TrimLeft(line[5:], " \t")
		if hasWordPrefix(rest, "def") {
			return "func", identAt(rest, 3), true
		}
	case hasWordPrefix(line, "class"):
		return "class", identAt(line, 5), true
	case hasWordPrefix(line, "import"), hasWordPrefix(line, "from"):
		return "import", "", true
	case hasWordPrefix(line, "if") && bytes.Contains(line, []byte("__name__")):
		return "main", "", true
	case startsWithAny(line, ")", "]", "}", `"`, "'"),
		hasWordPrefix(line, "else"), hasWordPrefix(line, "elif"),
		hasWordPrefix(line, "except"), hasWordPrefix(line, "finally"):
		// A closing bracket, a docstring, or the rest of a top-level
		// if/try: part of what's above.
		return "", "", true
	}
	if name := identAt(line, 0); name != "" {
		rest := bytes.TrimLeft(line[len(name):], " \t")
		if len(rest) > 0 && (rest[0] == ':' || rest[0] == '=' && (len(rest) == 1 || rest[1] != '=')) {
			return "var", name, true
		}
	}
	return "", "", false
}

// pythonScan tracks triple-quoted strings across lines: st.kind is the
// quote byte of an open one. Comments and single-quoted strings end
// with the line.
func pythonScan(st scanState, line []byte) scanState {
	i := 0
	if st.kind != 0 {
		end := pythonTripleEnd(line, 0, st.kind)
		if end < 0 {
			return st
		}
		i, st = end, scanState{}
	}
	for i < len(line) {
		switch c := line[i]; c {
		case '#':
			return st
		case '"', '\'':
			if i+2 < len(line) && line[i+1] == c && line[i+2] == c {
				end := pythonTripleEnd(line, i+3, c)
				if end < 0 {
					return scanState{kind: c}
				}
				i = end
				continue
			}
			i = lineSkipQuoted(line, i, c)
			continue
		}
		i++
	}
	return st
}

// pythonTripleEnd returns the index just past the closing triple quote
// of q at or after i, or -1 if the string doesn't close on this line.
func pythonTripleEnd(line []byte, i int, q byte) int {
	for j := i; j < len(line); j++ {
		if line[j] == '\\' {
			j++
			continue
		}
		if j+2 < len(line) && line[j] == q && line[j+1] == q && line[j+2] == q {
			return j + 3
		}
	}
	return -1
}
