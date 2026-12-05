package deck

import "bytes"

// lineLang describes a language to lineSegment: which lines start a
// top-level item, which lines above an item belong to it, and how to
// tell when a line starts inside a multi-line string or comment.
//
// lineSegment is a structural heuristic, not a parser, the same bar as
// BashSegmenter and CSegmenter: it only looks at lines starting in
// column 0, which is where every style guide for these languages puts
// top-level items.
type lineLang struct {
	// item classifies a non-blank line starting in column 0 (and not
	// inside a multi-line string or comment):
	//   - ok=true, kind != "": the line starts an item of that kind,
	//     defining name (or "" if it defines no single name).
	//   - ok=true, kind == "": the line continues the current card (a
	//     closing brace, a Rust `where`, a Python `else:`).
	//   - ok=false: some other top-level code; it starts a card of kind
	//     other, or continues the current card if other is "".
	item  func(line []byte) (kind, name string, ok bool)
	other string

	// attach reports whether a column-0 line travels with the item
	// directly below it: a doc comment, a decorator, an attribute. A
	// blank or indented line in between breaks the run.
	attach func(line []byte) bool

	// merge lists the kinds whose consecutive cards become one card,
	// like a run of imports. mergeShort lists the kinds that merge only
	// while each is a single line, like a run of `X = 1` assignments: a
	// multi-line statement gets a card of its own. A merged card with
	// more than one name has none.
	merge, mergeShort map[string]bool

	// scan, if set, reads one line (without its '\n') starting in state
	// st and returns the state the next line starts in. A non-zero
	// state means the next line starts inside a multi-line string or
	// comment, so it can't start an item.
	scan func(st scanState, line []byte) scanState
}

// scanState is where a line starts, for lineLang.scan: in code (the
// zero value) or inside some multi-line construct, which kind and n
// say in a way only that language's scan reads.
type scanState struct {
	kind byte
	n    int
}

// lineSegment segments src by lang's rules. Content before the first
// item is a "preamble" card; a file with no items is one preamble card.
// Every card starts at the beginning of a line, so every card but the
// last ends with a newline.
func lineSegment(src []byte, lang lineLang) []Card {
	if len(src) == 0 {
		return nil
	}
	type item struct {
		start, titleAt int
		kind, name     string
		named          int  // how many named items merged into this one
		multiLine      bool // has a line other than its items' own first lines
	}
	var items []item
	var st scanState
	attachStart := -1
	attachDepth := 0 // brackets the attached lines leave open
	for pos := 0; pos < len(src); {
		lineStart := pos
		line, next := bashLine(src, pos)
		line = bytes.TrimRight(line, "\r")
		pos = next

		inside := st != (scanState{})
		if lang.scan != nil {
			st = lang.scan(st, line)
		}
		if n := len(items); n > 0 && len(bytes.TrimSpace(line)) > 0 && (inside || line[0] == ' ' || line[0] == '\t') {
			items[n-1].multiLine = true
		}
		switch {
		case inside:
			continue
		case attachStart >= 0 && attachDepth > 0:
			// The rest of a decorator's or attribute's arguments:
			// `@Component({` ... `})`.
			attachDepth += bracketBalance(line)
			continue
		case len(bytes.TrimSpace(line)) == 0, line[0] == ' ', line[0] == '\t':
			attachStart = -1
			continue
		case lang.attach != nil && lang.attach(line):
			if attachStart < 0 {
				attachStart, attachDepth = lineStart, 0
			}
			if line[0] == '@' || line[0] == '#' && len(line) > 1 && line[1] == '[' {
				attachDepth += bracketBalance(line)
			}
			continue
		}

		kind, name, ok := lang.item(line)
		if !ok {
			kind, name = lang.other, ""
		}
		start := lineStart
		if attachStart >= 0 {
			start = attachStart
		}
		attachStart = -1
		if kind == "" {
			if n := len(items); n > 0 {
				items[n-1].multiLine = true
			}
			continue
		}
		if n := len(items); n > 0 && items[n-1].kind == kind && (lang.merge[kind] || lang.mergeShort[kind] && !items[n-1].multiLine && !bytes.HasSuffix(bytes.TrimSpace(line), []byte("{")) && bracketBalance(line) <= 0) {
			if name != "" {
				items[n-1].named++
			}
			continue
		}
		it := item{start: start, titleAt: lineStart, kind: kind, name: name}
		if name != "" {
			it.named = 1
		}
		items = append(items, it)
	}

	if len(items) == 0 {
		return []Card{{Title: firstLine(src), Span: [2]int{0, len(src)}, Kind: "preamble"}}
	}
	var cards []Card
	if items[0].start > 0 {
		cards = append(cards, Card{Title: firstLine(src), Span: [2]int{0, items[0].start}, Kind: "preamble"})
	}
	for i, it := range items {
		end := len(src)
		if i+1 < len(items) {
			end = items[i+1].start
		}
		name := it.name
		if it.named > 1 {
			name = ""
		}
		cards = append(cards, Card{Title: firstLine(src[it.titleAt:]), Span: [2]int{it.start, end}, Kind: it.kind, Name: name})
	}
	return cards
}

// bracketBalance is the number of '(', '[' and '{' in line minus the
// number of ')', ']' and '}'. Brackets in strings count too; it's only
// used on decorator and attribute lines, where that's rare.
func bracketBalance(line []byte) int {
	n := 0
	for _, c := range line {
		switch c {
		case '(', '[', '{':
			n++
		case ')', ']', '}':
			n--
		}
	}
	return n
}

// hasWordPrefix reports whether line starts with word followed by a
// non-identifier byte or the end of the line.
func hasWordPrefix(line []byte, word string) bool {
	if !bytes.HasPrefix(line, []byte(word)) {
		return false
	}
	return len(line) == len(word) || !isIdentByte(line[len(word)])
}

func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// identAt returns the identifier starting at line[i] (after any spaces),
// or "".
func identAt(line []byte, i int) string {
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	j := i
	for j < len(line) && isIdentByte(line[j]) {
		j++
	}
	if j == i || line[i] >= '0' && line[i] <= '9' {
		return ""
	}
	return string(line[i:j])
}

// startsWithAny reports whether line starts with any of prefixes.
func startsWithAny(line []byte, prefixes ...string) bool {
	for _, p := range prefixes {
		if bytes.HasPrefix(line, []byte(p)) {
			return true
		}
	}
	return false
}

// lineSkipQuoted returns the index just past the closing quote of the
// string starting at line[i] (which is the opening quote q), honoring
// backslash escapes, or len(line) if it doesn't close on this line.
func lineSkipQuoted(line []byte, i int, q byte) int {
	for j := i + 1; j < len(line); j++ {
		switch line[j] {
		case '\\':
			j++
		case q:
			return j + 1
		}
	}
	return len(line)
}
