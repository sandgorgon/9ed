package main

import (
	"math"
	"os"
	"testing"
	"unicode"

	"github.com/sandgorgon/tui/cell"
	"github.com/sandgorgon/tui/style"
	"github.com/sandgorgon/tui/tui"
)

func luminance(c cell.Color) float64 {
	ch := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func contrast(a, b cell.Color) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// 9ed owns every color: no cell is left to the terminal's, the shade
// is distinct from the background, and every letter on screen — prose on the current card's shade included, which
// used to be the terminal's own text color there and could vanish — is
// readable against its background, in both themes.
func TestEveryColorIsTheThemes(t *testing.T) {
	src, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []style.Appearance{style.Dark, style.Light} {
		seg := segmenterFor("README.md", src)
		m := newModel("README.md", src, seg, seg.Segment(src), nil, nil)
		m.theme = themeFor(a)
		const w, h = 84, 30
		m.width, m.height = w, h
		m.cursor = 2 // prose, under the current card's shade
		buf := tui.NewApp(m, w, h).Buffer()
		worst := 99.0
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := buf.At(x, y)
				if c.Style.Fg.Kind == cell.ColorKindDefault || c.Style.Bg.Kind == cell.ColorKindDefault {
					t.Fatalf("%v: cell (%d,%d) %q is left in the terminal's colors: %+v", a, x, y, c.Rune, c.Style)
				}
				fg, bg := c.Style.Fg, c.Style.Bg
				if c.Style.Attr&cell.AttrReverse != 0 {
					fg, bg = bg, fg
				}
				if unicode.IsLetter(c.Rune) {
					worst = min(worst, contrast(fg, bg))
				}
			}
		}
		if worst < 4.0 {
			t.Errorf("%v: the least readable letter has contrast %.2f, want >= 4.0", a, worst)
		}
		if k := contrast(currentCardBg(m.theme), m.theme.Background); k < 1.07 {
			t.Errorf("%v: the current card's shade is too close to the background (%.3f)", a, k)
		}
	}
	m := &model{}
	if _, ok := any(m).(tui.BaseColorer); !ok {
		t.Error("model should be a tui.BaseColorer")
	}
	if _, ok := any(&browseModel{}).(tui.BaseColorer); !ok {
		t.Error("browseModel should be a tui.BaseColorer")
	}
}
