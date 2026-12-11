package deck

import (
	"os"
	"strings"
	"testing"
)

func TestBashSegmenter(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []Card
	}{
		{
			name: "empty file",
			src:  "",
			want: nil,
		},
		{
			name: "no functions at all falls back to one preamble card",
			src:  "#!/bin/bash\necho hi\n",
			want: []Card{{Kind: "preamble", Title: "#!/bin/bash"}},
		},
		{
			name: "single function, brace on the same line",
			src:  "#!/bin/bash\n\ngreet() {\n\techo hi\n}\n",
			want: []Card{
				{Kind: "preamble", Title: "#!/bin/bash"},
				{Kind: "func", Title: "greet() {", Name: "greet"},
			},
		},
		{
			name: "function keyword form without parens",
			src:  "function greet {\n\techo hi\n}\n",
			want: []Card{{Kind: "func", Title: "function greet {", Name: "greet"}},
		},
		{
			name: "brace on its own next line",
			src:  "greet()\n{\n\techo hi\n}\n",
			want: []Card{{Kind: "func", Title: "greet()", Name: "greet"}},
		},
		{
			name: "leading comment block attaches to the following function",
			src:  "# greet prints a hello.\n# it takes no arguments.\ngreet() {\n\techo hi\n}\n",
			want: []Card{{Kind: "func", Title: "greet() {", Name: "greet"}},
		},
		{
			name: "indented function inside another function is not top-level",
			src:  "outer() {\n\tinner() {\n\t\techo hi\n\t}\n\tinner\n}\n",
			want: []Card{{Kind: "func", Title: "outer() {", Name: "outer"}},
		},
		{
			name: "two functions in sequence",
			src:  "a() {\n\techo a\n}\n\nb() {\n\techo b\n}\n",
			want: []Card{
				{Kind: "func", Title: "a() {", Name: "a"},
				{Kind: "func", Title: "b() {", Name: "b"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := []byte(tt.src)
			cards := BashSegmenter{}.Segment(src)
			assertCoverage(t, src, cards)

			if len(cards) != len(tt.want) {
				t.Fatalf("got %d cards, want %d: %+v", len(cards), len(tt.want), cards)
			}
			for i, c := range cards {
				if c.Kind != tt.want[i].Kind || c.Title != tt.want[i].Title || c.Name != tt.want[i].Name {
					t.Errorf("card %d = {Kind: %q, Title: %q, Name: %q}, want {Kind: %q, Title: %q, Name: %q}",
						i, c.Kind, c.Title, c.Name, tt.want[i].Kind, tt.want[i].Title, tt.want[i].Name)
				}
			}
		})
	}
}

func TestBashSegmenterGolden(t *testing.T) {
	src, err := os.ReadFile("testdata/bash/sample.sh")
	if err != nil {
		t.Fatal(err)
	}
	cards := BashSegmenter{}.Segment(src)
	assertCoverage(t, src, cards)
	golden(t, "bash_sample", cards)
}

func TestBashSegmenterTopLevelAndHeredocs(t *testing.T) {
	src := "#!/usr/bin/env bash\nset -e\n\n" +
		"usage() {\n  cat <<USAGE\nhelp() {\n}\nDon't forget: it's destructive.\nUSAGE\n}\n\n" +
		"log() { printf '%s\\n' \"$*\" >&2; }\n" +
		"main() {\n  run <<-'EOF'\n\tbuild() {\n\tEOF\n  echo $(( 1 << 2 ))\n}\n\n" +
		"case \"$1\" in\n  -n) DRY=1 ;;\nesac\nmain \"$@\"\n"
	cards := BashSegmenter{}.Segment([]byte(src))
	assertCoverage(t, []byte(src), cards)
	var got []string
	for _, c := range cards {
		got = append(got, c.Kind+" "+c.Title)
	}
	want := []string{
		"preamble #!/usr/bin/env bash",
		"func usage() {", // help() { inside the heredoc isn't a function
		"func log() { printf '%s\\n' \"$*\" >&2; }",
		"func main() {", // nor build() { inside a <<- heredoc
		"top-level case \"$1\" in",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("cards:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	// usage's card ends after its } and the blank line, not in the
	// heredoc's own } line.
	if body := src[cards[1].Span[0]:cards[1].Span[1]]; !strings.HasSuffix(body, "USAGE\n}\n\n") {
		t.Errorf("usage card = %q", body)
	}
}

func TestBashHeredocs(t *testing.T) {
	cases := []struct {
		src  string
		want []string
	}{
		{"cat <<EOF\na\nEOF\nx\n", []string{"a\nEOF\n"}},
		{"cat <<'EOF'\n$a\nEOF\n", []string{"$a\nEOF\n"}},
		{"cat <<\"E O\"\na\nE O\n", []string{"a\nE O\n"}},
		{"cat <<-EOF\n\ta\n\tEOF\nx\n", []string{"\ta\n\tEOF\n"}},
		{"cat <<A <<B\n1\nA\n2\nB\n", []string{"1\nA\n", "2\nB\n"}},
		{"cat <<<\"word\"\nx\n", nil},    // a here-string
		{"echo $(( 1 << 2 ))\nx\n", nil}, // a shift
		{"cat <<EOF\nnever ends\n", []string{"never ends\n"}},
	}
	for _, c := range cases {
		var got []string
		for _, h := range BashHeredocs([]byte(c.src)) {
			got = append(got, c.src[h[0]:h[1]])
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("BashHeredocs(%q) = %q, want %q", c.src, got, c.want)
		}
	}
}
