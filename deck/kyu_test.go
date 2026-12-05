package deck

import (
	"os"
	"strings"
	"testing"
)

func TestKyuSegmenter(t *testing.T) {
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
			name: "unparseable source falls back to one preamble card",
			src:  ")))",
			want: []Card{{Kind: "preamble", Title: ")))"}},
		},
		{
			name: "comment-only file falls back to one preamble card",
			src:  "# just a comment, no statements\n",
			want: []Card{{Kind: "preamble", Title: "# just a comment, no statements"}},
		},
		{
			name: "single define",
			src:  "x := 5\n",
			want: []Card{{Kind: "define", Title: "x := 5", Name: "x"}},
		},
		{
			name: "leading comment becomes a preamble card",
			src:  "# a header comment\n\nx := 5\n",
			want: []Card{
				{Kind: "preamble", Title: "# a header comment"},
				{Kind: "define", Title: "x := 5", Name: "x"},
			},
		},
		{
			name: "define then field assign — assign has no Name (mutates, doesn't define)",
			src:  "x := 0\n\njob.ctl = \"stop\"\n",
			want: []Card{
				{Kind: "define", Title: "x := 0", Name: "x"},
				{Kind: "assign", Title: "job.ctl = \"stop\""},
			},
		},
		{
			name: "extra whitespace before := doesn't affect the identifier's start",
			src:  "x   :=   5\n",
			want: []Card{{Kind: "define", Title: "x   :=   5", Name: "x"}},
		},
		{
			name: "background expression statement — card starts at the command, not the &",
			src:  "x := 1\n\n%sleep \"5\" &\n",
			want: []Card{
				{Kind: "define", Title: "x := 1", Name: "x"},
				{Kind: "expr", Title: "%sleep \"5\" &"},
			},
		},
		{
			name: "bind statement",
			src:  "bind /a, /b\n",
			want: []Card{{Kind: "bind", Title: "bind /a, /b"}},
		},
		{
			name: "bare expr statement",
			src:  "1 + 2 * 3\n",
			want: []Card{{Kind: "expr", Title: "1 + 2 * 3"}},
		},
		{
			name: "pipe/closure/field-access expr statement starts at its leftmost ident",
			src:  "jobs | where { |j| j.status == \"running\" }\n",
			want: []Card{{Kind: "expr", Title: "jobs | where { |j| j.status == \"running\" }"}},
		},
		{
			name: "three statements in order",
			src:  "a := 1\n\nb := a + 1\n\nbind /x, /y\n",
			want: []Card{
				{Kind: "define", Title: "a := 1", Name: "a"},
				{Kind: "define", Title: "b := a + 1", Name: "b"},
				{Kind: "bind", Title: "bind /x, /y"},
			},
		},
		{
			name: "unbind statement",
			src:  "unbind /mnt\n",
			want: []Card{{Kind: "unbind", Title: "unbind /mnt"}},
		},
		{
			name: "external call statement",
			src:  "%vim foo\n",
			want: []Card{{Kind: "expr", Title: "%vim foo"}},
		},
		{
			name: "top-level while loop is an expr statement, not corrupted into a stmt fallback",
			src:  "while true {\n\tbreak\n}\n",
			want: []Card{{Kind: "expr", Title: "while true {"}},
		},
		{
			name: "bind, unbind, external call, and while in sequence",
			src:  "bind /a, /b\n\nunbind /b\n\n%ls\n\nwhile false {\n\tcontinue\n}\n",
			want: []Card{
				{Kind: "bind", Title: "bind /a, /b"},
				{Kind: "unbind", Title: "unbind /b"},
				{Kind: "expr", Title: "%ls"},
				{Kind: "expr", Title: "while false {"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := []byte(tt.src)
			cards := KyuSegmenter{}.Segment(src)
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

func TestKyuSegmenterGolden(t *testing.T) {
	src, err := os.ReadFile("testdata/kyu/sample.kyu")
	if err != nil {
		t.Fatal(err)
	}
	cards := KyuSegmenter{}.Segment(src)
	assertCoverage(t, src, cards)
	golden(t, "kyu_sample", cards)
}

// TestKyuCardsStartAtLineStarts: statements sharing a line stay in one
// card, and indentation goes with the statement after it, so every card
// but the last ends with a newline (which editing and saving rely on).
func TestKyuCardsStartAtLineStarts(t *testing.T) {
	cases := []struct {
		src   string
		cards []string
	}{
		{"a := 1; b := 2\nc := 3\n", []string{"a := 1; b := 2\n", "c := 3\n"}},
		{"  x := 1\ny := 2\n", []string{"  x := 1\n", "y := 2\n"}},
		{"x := 1 # c\ny := 2", []string{"x := 1 # c\n", "y := 2"}},
	}
	for _, c := range cases {
		cards := KyuSegmenter{}.Segment([]byte(c.src))
		assertCoverage(t, []byte(c.src), cards)
		var got []string
		for _, card := range cards {
			got = append(got, c.src[card.Span[0]:card.Span[1]])
		}
		if strings.Join(got, "|") != strings.Join(c.cards, "|") {
			t.Errorf("Segment(%q) = %q, want %q", c.src, got, c.cards)
		}
	}
}
