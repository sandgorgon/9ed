package deck

import (
	"bytes"
	"regexp"
)

// JSSegmenter segments JavaScript and TypeScript source into one card
// per top-level declaration — function, class, interface, type, enum,
// namespace, const/let/var, `export default` — with the comments and
// decorators directly above it, plus runs of imports, of re-exports, and
// of other top-level statements. Block comments and template literals
// are tracked across lines; see lineSegment for the rest of the rules.
type JSSegmenter struct{}

func (JSSegmenter) Segment(src []byte) []Card { return lineSegment(src, jsLang) }

var jsLang = lineLang{
	item:       jsItem,
	other:      "stmt",
	attach:     func(line []byte) bool { return startsWithAny(line, "//", "/*", "@") },
	merge:      map[string]bool{"import": true, "export": true},
	mergeShort: map[string]bool{"stmt": true},
	scan:       jsScan,
}

// jsDeclRe matches a top-level declaration: optional export/default and
// TypeScript modifiers, the keyword (group 1), and the name (group 2).
var jsDeclRe = regexp.MustCompile(`^(?:export\s+)?(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?(?:async\s+)?(function\s*\*?|class|interface|type|const\s+enum|enum|namespace|module|const|let|var)(?:\s+|\s*\*\s*|$)([A-Za-z_$][\w$]*)?`)

func jsItem(line []byte) (kind, name string, ok bool) {
	switch {
	case hasWordPrefix(line, "import") && !bytes.HasPrefix(line, []byte("import(")) && !bytes.HasPrefix(line, []byte("import.")):
		return "import", "", true
	case startsWithAny(line, "}", ")", "]", "."):
		return "", "", true
	}
	if m := jsDeclRe.FindSubmatch(line); m != nil {
		kw := string(bytes.Fields(m[1])[0])
		switch kw {
		case "function", "class", "interface", "type", "enum", "namespace", "const", "let", "var":
		case "module":
			kw = "namespace"
		default: // "function*"
			kw = "function"
		}
		if bytes.HasPrefix(m[1], []byte("const")) && bytes.Contains(m[1], []byte("enum")) {
			kw = "enum"
		}
		return kw, string(m[2]), true
	}
	if hasWordPrefix(line, "export") {
		rest := bytes.TrimLeft(line[len("export"):], " \t")
		if hasWordPrefix(rest, "default") {
			return "default", "", true
		}
		return "export", "", true // `export { a, b }`, `export * from "x"`
	}
	return "", "", false
}

// jsScan tracks a block comment (kind 'c') or template literal (kind
// 't') left open at the end of a line. Ordinary strings and line
// comments end with the line. Regex literals aren't recognized, so a
// quote inside one can hide the rest of its line, but not later lines.
func jsScan(st scanState, line []byte) scanState {
	for i := 0; i < len(line); {
		switch st.kind {
		case 'c':
			if end := bytes.Index(line[i:], []byte("*/")); end >= 0 {
				i += end + 2
				st = scanState{}
				continue
			}
			return st
		case 't':
			switch line[i] {
			case '\\':
				i += 2
			case '`':
				st = scanState{}
				i++
			default:
				i++
			}
			continue
		}
		switch c := line[i]; {
		case bytes.HasPrefix(line[i:], []byte("//")):
			return st
		case bytes.HasPrefix(line[i:], []byte("/*")):
			st = scanState{kind: 'c'}
			i += 2
		case c == '`':
			st = scanState{kind: 't'}
			i++
		case c == '"' || c == '\'':
			i = lineSkipQuoted(line, i, c)
		default:
			i++
		}
	}
	return st
}
