package deck

import (
	"bytes"
	"regexp"
	"strings"
)

// YAMLSegmenter segments YAML into one card per top-level mapping key
// (kind "key", named by the key) or top-level sequence item (kind
// "item"), with the comments and `---` document marker directly above
// it. Everything indented belongs to the card above it. Content before
// the first key or item is the preamble. A line-based heuristic: a
// multi-line quoted scalar with a line at column 0 isn't recognized as
// one.
type YAMLSegmenter struct{}

func (YAMLSegmenter) Segment(src []byte) []Card { return lineSegment(src, yamlLang) }

var yamlLang = lineLang{
	item: yamlItem,
	attach: func(line []byte) bool {
		return line[0] == '#' || bytes.Equal(bytes.TrimRight(line, " \t"), []byte("---")) || bytes.HasPrefix(line, []byte("--- "))
	},
}

// yamlKeyRe matches a top-level mapping key: a plain, single-quoted or
// double-quoted key followed by ':' and a space or the end of the line.
var yamlKeyRe = regexp.MustCompile(`^("(?:[^"\\]|\\.)*"|'(?:[^']|'')*'|[^\s#:\-?\[\]{},&*!|>'"%@` + "`" + `][^#]*?|-[^\s#][^#]*?)\s*:(?:\s|$)`)

func yamlItem(line []byte) (kind, name string, ok bool) {
	if line[0] == '-' && (len(line) == 1 || line[1] == ' ' || line[1] == '\t') {
		return "item", "", true
	}
	if m := yamlKeyRe.FindSubmatch(line); m != nil {
		key := string(m[1])
		if len(key) >= 2 && (key[0] == '"' || key[0] == '\'') {
			key = key[1 : len(key)-1]
		}
		return "key", key, true
	}
	return "", "", true
}

// TOMLSegmenter segments TOML into one card per table header (`[name]`,
// kind "table") or array-of-tables header (`[[name]]`, kind "array"),
// each named by the table's name and carrying the comments directly
// above it. Keys before the first table are the preamble. Multi-line
// strings are tracked, so a `[x]` line inside one isn't taken for a
// header.
type TOMLSegmenter struct{}

func (TOMLSegmenter) Segment(src []byte) []Card { return lineSegment(src, tomlLang) }

var tomlLang = lineLang{
	item:   tomlItem,
	attach: func(line []byte) bool { return line[0] == '#' },
	scan:   tomlScan,
}

// tomlHeaderRe matches a table or array-of-tables header line, with
// the name in group 2.
var tomlHeaderRe = regexp.MustCompile(`^(\[\[?)\s*([A-Za-z0-9_\-."' ]+?)\s*\]\]?\s*(?:#.*)?$`)

func tomlItem(line []byte) (kind, name string, ok bool) {
	m := tomlHeaderRe.FindSubmatch(line)
	if m == nil {
		return "", "", true
	}
	name = strings.ReplaceAll(string(m[2]), `"`, "")
	if len(m[1]) == 2 {
		return "array", name, true
	}
	return "table", name, true
}

// tomlScan tracks a multi-line string left open: st.kind is its quote
// byte (`"""` or `”'`). Basic strings honor backslash escapes;
// literal strings don't.
func tomlScan(st scanState, line []byte) scanState {
	i := 0
	for i < len(line) {
		if st.kind != 0 {
			q := []byte{st.kind, st.kind, st.kind}
			j := i
			for ; j < len(line); j++ {
				if st.kind == '"' && line[j] == '\\' {
					j++
					continue
				}
				if bytes.HasPrefix(line[j:], q) {
					break
				}
			}
			if j >= len(line) {
				return st
			}
			// A closing run can be up to five quotes long ("""a""""").
			j += 3
			for k := 0; k < 2 && j < len(line) && line[j] == st.kind; k++ {
				j++
			}
			i, st = j, scanState{}
			continue
		}
		switch c := line[i]; c {
		case '#':
			return st
		case '"', '\'':
			if i+2 < len(line) && line[i+1] == c && line[i+2] == c {
				st = scanState{kind: c}
				i += 3
				continue
			}
			if c == '\'' {
				if end := bytes.IndexByte(line[i+1:], '\''); end >= 0 {
					i += end + 2
				} else {
					i = len(line)
				}
				continue
			}
			i = lineSkipQuoted(line, i, c)
		default:
			i++
		}
	}
	return st
}
