package deck

import (
	"bytes"
	"regexp"
)

// RustSegmenter segments Rust source into one card per top-level item —
// fn, struct, enum, trait, impl, mod, type, const, static, union,
// macro_rules!, extern block — with the doc comments and attributes
// directly above it, and runs of `use` declarations. Inner attributes
// and `//!` docs at the top are the preamble. Block comments (which
// nest in Rust), strings and raw strings are tracked so an item-like
// line inside one isn't taken for a real one; see lineSegment for the
// rest of the rules.
type RustSegmenter struct{}

func (RustSegmenter) Segment(src []byte) []Card { return lineSegment(src, rustLang) }

var rustLang = lineLang{
	item: rustItem,
	attach: func(line []byte) bool {
		return startsWithAny(line, "///", "/*") ||
			bytes.HasPrefix(line, []byte("//")) && !bytes.HasPrefix(line, []byte("//!")) ||
			bytes.HasPrefix(line, []byte("#[")) && !bytes.HasPrefix(line, []byte("#!["))
	},
	merge: map[string]bool{"use": true},
	scan:  rustScan,
}

// rustItemRe matches the start of a top-level item: visibility, then
// qualifiers, then the keyword (group 1) and, for most items, its name
// (group 2).
var rustItemRe = regexp.MustCompile(`^(?:pub(?:\s*\([^)]*\))?\s+)?(?:(?:default|const|async|unsafe|extern\s*(?:"[^"]*")?)\s+)*(macro_rules!|(?:fn|struct|enum|trait|impl|mod|type|const|static|union|use|extern\s+crate|extern)\b)\s*(?:mut\s+)?([A-Za-z_][A-Za-z0-9_]*)?`)

func rustItem(line []byte) (kind, name string, ok bool) {
	m := rustItemRe.FindSubmatch(line)
	if m == nil {
		return "", "", false
	}
	kw := string(m[1])
	name = string(m[2])
	switch {
	case kw == "macro_rules!":
		return "macro", name, true
	case kw == "use", bytes.HasPrefix(m[1], []byte("extern")) && len(kw) > len("extern"):
		return "use", "", true
	case kw == "extern":
		return "extern", "", true
	case kw == "impl":
		// `impl<T> Trait for Type`: no single name of its own.
		return "impl", "", true
	}
	return kw, name, true
}

// rustScan tracks what a line can leave open: a block comment (kind
// 'c', n its nesting depth), a string (kind 's'), or a raw string
// (kind 'r', n its number of '#'s).
func rustScan(st scanState, line []byte) scanState {
	for i := 0; i < len(line); {
		switch st.kind {
		case 'c':
			switch {
			case bytes.HasPrefix(line[i:], []byte("*/")):
				st.n--
				if st.n == 0 {
					st = scanState{}
				}
				i += 2
			case bytes.HasPrefix(line[i:], []byte("/*")):
				st.n++
				i += 2
			default:
				i++
			}
			continue
		case 's':
			if line[i] == '\\' {
				i += 2
				continue
			}
			if line[i] == '"' {
				st = scanState{}
			}
			i++
			continue
		case 'r':
			if line[i] == '"' && rustHashesAt(line, i+1) >= st.n {
				i += 1 + st.n
				st = scanState{}
				continue
			}
			i++
			continue
		}

		switch c := line[i]; {
		case bytes.HasPrefix(line[i:], []byte("//")):
			return st
		case bytes.HasPrefix(line[i:], []byte("/*")):
			st = scanState{kind: 'c', n: 1}
			i += 2
		case c == '"':
			st = scanState{kind: 's'}
			i++
		case c == 'r' && (i == 0 || !isIdentByte(line[i-1])) && i+1 < len(line) && (line[i+1] == '"' || line[i+1] == '#'):
			n := rustHashesAt(line, i+1)
			if i+1+n < len(line) && line[i+1+n] == '"' {
				st = scanState{kind: 'r', n: n}
				i += 2 + n
			} else {
				i++
			}
		case c == '\'':
			// A char literal ('x', '\n', '\u{1F600}') or a lifetime ('a).
			if i+1 < len(line) && line[i+1] == '\\' {
				i = lineSkipQuoted(line, i, '\'')
			} else if i+2 < len(line) && line[i+2] == '\'' {
				i += 3
			} else {
				i++
			}
		default:
			i++
		}
	}
	return st
}

// rustHashesAt counts the '#'s starting at line[i].
func rustHashesAt(line []byte, i int) int {
	n := 0
	for i+n < len(line) && line[i+n] == '#' {
		n++
	}
	return n
}
