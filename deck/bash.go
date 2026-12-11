package deck

import (
	"bytes"
	"regexp"
)

// BashSegmenter segments Bash/POSIX-shell source into one card per
// top-level function definition — `name() {`, `function name {`, or
// `function name() {` (brace on the same line, or alone on the next
// non-blank line, both common styles) — unindented (column 0) so a
// nested function inside another function's body isn't mistaken for a
// top-level one, plus a leading "preamble" card for the shebang line,
// top-level statements, and anything else before the first function.
// A function's card ends at its closing '}' — an unindented line
// starting with '}', or the definition line itself for a one-liner —
// and the blank lines after it; top-level code between there and the
// next function (or the end of the file) is a "top-level" card of its
// own, rather than part of the function above it. When no closing brace
// is found that way (an indented '}'), the function's card runs to the
// next function, as before. If the source has no top-level function
// definitions at all, it becomes one "preamble" card covering the whole
// file, the same fallback shape as MarkdownSegmenter/GoSegmenter.
// Heredoc bodies (see BashHeredocs) are skipped: a function-like or
// '}' line inside one isn't taken for code. This is otherwise a "good
// enough" structural heuristic, not a real shell grammar — it doesn't
// track quoting.
type BashSegmenter struct{}

// bashFuncRe matches an unindented Bash function definition line whose
// '{' is on the same line: `function name`, `function name()`, or bare
// `name()`, each followed (with optional whitespace) by '{'. Exactly one
// of the two capturing groups is non-empty depending on which form
// matched — see bashFuncName.
var bashFuncRe = regexp.MustCompile(`^(?:function\s+([A-Za-z_][A-Za-z0-9_]*)(?:\s*\(\s*\))?|([A-Za-z_][A-Za-z0-9_]*)\s*\(\s*\))\s*\{`)

// bashFuncHeaderRe matches the same forms as bashFuncRe but with nothing
// after the name/parens — the brace-on-its-own-next-line style; Segment
// only treats a header match as a function def once it's confirmed the
// next non-blank line is a lone '{'.
var bashFuncHeaderRe = regexp.MustCompile(`^(?:function\s+([A-Za-z_][A-Za-z0-9_]*)(?:\s*\(\s*\))?|([A-Za-z_][A-Za-z0-9_]*)\s*\(\s*\))\s*$`)

// bashFuncName returns the captured function name from a bashFuncRe or
// bashFuncHeaderRe submatch slice (as returned by FindSubmatch): group 1
// for the `function name` form, group 2 for the bare `name()` form —
// exactly one is non-empty when m is a real match.
func bashFuncName(m [][]byte) string {
	if len(m) < 3 {
		return ""
	}
	if len(m[1]) > 0 {
		return string(m[1])
	}
	return string(m[2])
}

func (BashSegmenter) Segment(src []byte) []Card {
	if len(src) == 0 {
		return nil
	}
	type fn struct {
		spanStart int // includes an attached leading '#' comment block, if any
		declStart int // the def line itself, for Title
		name      string
		end       int // just past its closing '}' line, or -1 if not found
	}
	var fns []fn
	heredocs := BashHeredocs(src)
	inHeredoc := func(pos int) bool {
		for _, h := range heredocs {
			if pos >= h[0] && pos < h[1] {
				return true
			}
		}
		return false
	}

	pos := 0
	for pos < len(src) {
		lineStart := pos
		line, next := bashLine(src, pos)
		if inHeredoc(lineStart) {
			pos = next
			continue
		}
		if n := len(fns); n > 0 && fns[n-1].end < 0 && lineStart > fns[n-1].declStart && len(line) > 0 && line[0] == '}' {
			fns[n-1].end = next
		}

		name := ""
		if m := bashFuncRe.FindSubmatch(line); m != nil {
			name = bashFuncName(m)
		} else if m := bashFuncHeaderRe.FindSubmatch(bytes.TrimRight(line, "\r")); m != nil {
			if brace, ok := bashNextNonBlankLine(src, next); ok && bytes.Equal(brace, []byte("{")) {
				name = bashFuncName(m)
			}
		}
		if name != "" {
			f := fn{spanStart: bashAttachedCommentStart(src, lineStart), declStart: lineStart, name: name, end: -1}
			if bashOneLiner(line) {
				f.end = next
			}
			fns = append(fns, f)
		}
		pos = next
	}

	if len(fns) == 0 {
		return []Card{{Title: firstLine(src), Span: [2]int{0, len(src)}, Kind: "preamble"}}
	}

	var cards []Card
	if fns[0].spanStart > 0 {
		cards = append(cards, Card{
			Title: firstLine(src),
			Span:  [2]int{0, fns[0].spanStart},
			Kind:  "preamble",
		})
	}
	for i, f := range fns {
		end := len(src)
		if i+1 < len(fns) {
			end = fns[i+1].spanStart
		}
		top := end // where the top-level code after this function starts
		if f.end >= 0 && f.end <= end {
			top = f.end
			for top < end {
				line, next := bashLine(src, top)
				if len(bytes.TrimSpace(line)) > 0 {
					break
				}
				top = next // blank lines stay with the function
			}
		}
		cards = append(cards, Card{Title: firstLine(src[f.declStart:]), Span: [2]int{f.spanStart, top}, Kind: "func", Name: f.name})
		if top < end {
			cards = append(cards, Card{Title: firstLine(src[top:]), Span: [2]int{top, end}, Kind: "top-level"})
		}
	}
	return cards
}

// bashOneLiner reports whether a function definition line also closes
// the function — `f() { echo hi; }` — its braces balancing, outside
// quotes, ignoring a trailing comment.
func bashOneLiner(line []byte) bool {
	depth, quote := 0, byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
			return depth == 0 && i > 0
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

// bashHeredocRe finds a heredoc's start: << (not <<<), an optional '-'
// (leading tabs allowed before the terminator), and the terminating
// word, bare or quoted.
var bashHeredocRe = regexp.MustCompile(`(^|[^<])<<(-?)[ \t]*(?:'([^'\n]+)'|"([^"\n]+)"|\\?([A-Za-z_][A-Za-z0-9_]*))`)

// BashHeredocs returns the byte ranges of src's heredoc bodies, each
// from the line after its << to the end of its terminator line (or of
// the file, if the terminator never comes). Several heredocs started on
// one line follow one another, as in the shell. A << inside $(( )) or
// (( )) arithmetic, a shift, isn't one; a << inside a quoted string or
// a comment is (mis)taken for one, as this doesn't track quoting.
func BashHeredocs(src []byte) [][2]int {
	var out [][2]int
	pos := 0
	for pos < len(src) {
		line, next := bashLine(src, pos)
		pos = next
		type pending struct {
			word string
			tabs bool
		}
		var queue []pending
		for _, m := range bashHeredocRe.FindAllSubmatchIndex(line, -1) {
			before := line[:m[3]] // up to the "<<"
			if bytes.Count(before, []byte("((")) > bytes.Count(before, []byte("))")) {
				continue // arithmetic shift
			}
			word := ""
			for _, g := range []int{3, 4, 5} {
				if m[2*g] >= 0 {
					word = string(line[m[2*g]:m[2*g+1]])
				}
			}
			queue = append(queue, pending{word: word, tabs: m[4] < m[5]})
		}
		for _, h := range queue {
			start := pos
			for pos < len(src) {
				body, after := bashLine(src, pos)
				pos = after
				term := bytes.TrimRight(body, "\r")
				if h.tabs {
					term = bytes.TrimLeft(term, "\t")
				}
				if string(term) == h.word {
					break
				}
			}
			out = append(out, [2]int{start, pos})
		}
	}
	return out
}

// bashLine returns the line starting at pos (excluding its trailing
// '\n') and the offset of the following line.
func bashLine(src []byte, pos int) (line []byte, next int) {
	if nl := bytes.IndexByte(src[pos:], '\n'); nl >= 0 {
		return src[pos : pos+nl], pos + nl + 1
	}
	return src[pos:], len(src)
}

// bashNextNonBlankLine returns the first non-blank line at or after pos,
// trimmed of surrounding whitespace, or ok=false if only blank lines
// remain before EOF.
func bashNextNonBlankLine(src []byte, pos int) (line []byte, ok bool) {
	for pos < len(src) {
		l, next := bashLine(src, pos)
		if t := bytes.TrimSpace(l); len(t) > 0 {
			return t, true
		}
		pos = next
	}
	return nil, false
}

// bashAttachedCommentStart walks backward from declStart (the byte
// offset of a function definition's own line) over an unbroken run of
// unindented '#' comment lines immediately above it — no blank line in
// between — and returns where that run begins, so a function's own doc
// comment travels with it into its card's span, the same as GoSegmenter's
// Doc attachment. Returns declStart unchanged if there's no such run
// (including when declStart is 0, or the line above is blank or the
// shebang).
func bashAttachedCommentStart(src []byte, declStart int) int {
	start := declStart
	for start > 0 {
		// Find the previous line: [prevStart, start) is the line just
		// above, with its trailing '\n' at start-1.
		prevStart := bytes.LastIndexByte(src[:start-1], '\n') + 1 // 0 if no earlier '\n'
		line := bytes.TrimRight(src[prevStart:start-1], "\r")
		if len(line) == 0 || line[0] != '#' || (len(line) > 1 && line[1] == '!') {
			break // blank line, non-comment line, or a shebang — stop attaching
		}
		start = prevStart
	}
	return start
}
