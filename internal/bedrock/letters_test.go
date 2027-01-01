package bedrock

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

// page draws a sheet of 16 by 16 cells, where ink tells which pixels of a cell
// are set.
func page(cell int, ink map[int]image.Rectangle) []byte {
	im := image.NewNRGBA(image.Rect(0, 0, 16*cell, 16*cell))
	for i, r := range ink {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				im.SetNRGBA(i%16*cell+x, i/16*cell+y, color.NRGBA{255, 255, 255, 255})
			}
		}
	}
	return pngBytes(im)
}

func TestWidthsOfTheDefaultFont(t *testing.T) {
	if len([]rune(sheetSigns)) != 256 || len(sheetAdvance) != 256 || len(sheetIndex) != 256 {
		t.Fatalf("the sheet has %d signs with %d widths, %d of them different", len([]rune(sheetSigns)), len(sheetAdvance), len(sheetIndex))
	}
	a := loadAssets(nil)
	for text, want := range map[string]float64{"Hub": 18, "i": 2, "l": 3, "t": 4, "k": 5, "(Right Click!)": 60, " ": 4, "│ Name:": 36, "§lHub": 21, "§lGame Selector": 84, "é": 6, "§6": 0, "\x1d": 1} {
		if got := a.lineWidth(styledLines(text)[0]); got != want {
			t.Errorf("%q is %g wide, not %g", text, got, want)
		}
	}
}

func TestOneOddCharacterTakesTheWholeLineToThePages(t *testing.T) {
	lines := styledLines("plain│\nwith ✦ star\nplain again \ue205")
	for i, want := range []bool{false, true, false} {
		if got := lines[i][0].pages; got != want {
			t.Errorf("line %d: pages %v, not %v", i, got, want)
		}
	}
}

func TestPagesOfLettersAreDrawnAtHalfSize(t *testing.T) {
	a := loadAssets([]layer{{name: "font", files: map[string][]byte{
		"font/glyph_00.png": page(16, map[int]image.Rectangle{'A': image.Rect(2, 4, 8, 14), 'B': image.Rect(0, 0, 10, 16)}),
		"font/glyph_26.png": page(32, map[int]image.Rectangle{0x05: image.Rect(0, 0, 20, 32)}),
	}}})
	line := styledLines("AB ★§lA")[0]
	for i, want := range []struct{ x, width, unit, advance float64 }{{.5, 6, .5, 4}, {.5, 10, .5, 6}, {0, 0, 0, 4}, {.5, 20, .5, 11}, {.5, 6, .5, 4.5}} {
		g := a.sign(line[i].r, line[i].pages)
		if g.x != want.x || float64(g.ink.Dx()) != want.width || g.unit != want.unit || a.advance(line[i]) != want.advance || g.y != 0 {
			t.Errorf("%c: %+v, advance %g, not %+v", line[i].r, g, a.advance(line[i]), want)
		}
	}
}

func TestCharactersOfChineseBlocksHaveACell(t *testing.T) {
	ink := map[int]image.Rectangle{0x21: image.Rect(0, 0, 10, 14), 0x22: image.Rect(0, 0, 2, 14)}
	a := loadAssets([]layer{{name: "font", files: map[string][]byte{"font/glyph_34.png": page(16, ink), "font/glyph_a1.png": page(16, ink)}}})
	for r, want := range map[rune][2]float64{0x3421: {1.5, 8}, 0x3422: {3.5, 8}, 0xa121: {.5, 6}, 0xa122: {.5, 2}} {
		if g := a.sign(r, true); g.x != want[0] || g.advance != want[1] {
			t.Errorf("%U is at %g and %g wide, not %v", r, g.x, g.advance, want)
		}
	}
}

func TestIconsHaveTheirFullSizeInTheMiddleOfTheLine(t *testing.T) {
	a := loadAssets([]layer{{name: "font", files: map[string][]byte{
		"font/glyph_e2.png": page(32, map[int]image.Rectangle{1: image.Rect(3, 10, 13, 20), 2: image.Rect(0, 0, 32, 32)}),
		"font/glyph_e3.png": page(8, map[int]image.Rectangle{1: image.Rect(0, 0, 5, 8)}),
	}}})
	for r, want := range map[rune]struct{ width, y, advance float64 }{0xe201: {10, -12, 11}, 0xe202: {32, -12, 33}, 0xe301: {5, 0, 6}} {
		g := a.sign(r, false)
		if g.unit != 1 || float64(g.ink.Dx()) != want.width || g.y != want.y || g.advance != want.advance {
			t.Errorf("%x: %+v, not %+v", r, g, want)
		}
	}
	if g := a.sign(0xe203, false); g.tex != nil || g.advance != 1 {
		t.Errorf("an empty cell shows %+v", g)
	}
	// A page that nobody has shows where the character is.
	if g := a.sign(0xe500, false); g.tex != unknownSign.tex {
		t.Error("a character of a missing page is not to be seen")
	}
}

func TestCharactersBeyondThePagesAreBoxes(t *testing.T) {
	// The page that the low bits of the character would name is there.
	a := loadAssets([]layer{{name: "font", files: map[string][]byte{"font/glyph_f5.png": page(16, map[int]image.Rectangle{0xb0: image.Rect(0, 0, 4, 4)})}}})
	g := a.sign('\U0001f5b0', true)
	if g.tex != unknownSign.tex || g.advance != 4 {
		t.Errorf("drawn is %+v", g)
	}
	if !styledLines("Click to open \U0001f5b0")[0][0].pages {
		t.Error("its line is not written with the pages")
	}
}

func TestColoursKeepTheOtherCodes(t *testing.T) {
	line := styledLines("§l§oa§cb§rc§vd§7e")[0]
	if !line[1].bold || !line[1].slant || line[1].color != 0xff5555 {
		t.Errorf("after the colour: %+v", line[1])
	}
	if line[2].bold || line[2].set || line[3].color != 0xff6a00 || line[4].color != 0xaaaaaa {
		t.Errorf("then %+v", line[2:])
	}
}

func TestLinesBreakAtSpaces(t *testing.T) {
	a := loadAssets(nil)
	say := func(lines [][]styled) string {
		var out []string
		for _, line := range lines {
			s := ""
			for _, c := range line {
				s += string(c.r)
			}
			out = append(out, s)
		}
		return strings.Join(out, "|")
	}
	for _, tc := range []struct {
		text   string
		width  float64
		hyphen bool
		want   string
	}{
		{"aaa bbb ccc", 40, false, "aaa bbb|ccc"},
		{"aaa bbb ccc", 39, false, "aaa|bbb|ccc"},
		{"aaa\nbbb", 100, false, "aaa|bbb"},
		{"aaaaaa", 24, false, "aaaa|aa"},
		{"aaaaaa", 24, true, "aaa-|aaa"},
		{"a aaaaaa", 24, true, "a|aaa-|aaa"},
		{"a", 1, true, "a"},
		{"", 10, true, ""},
	} {
		if got := say(a.wrap(styledLines(tc.text), tc.width, tc.hyphen)); got != tc.want {
			t.Errorf("%q in %g: %q, not %q", tc.text, tc.width, got, tc.want)
		}
	}
}
