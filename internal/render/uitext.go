package render

import (
	"math"
	"strings"
	"unicode"
)

// Text is laid out as epaint's text_layout does it for one section of one font: glyphs advance on whole pixels,
// rows wrap at the last space that fits, and row heights and baselines are rounded to pixels.

type textGlyph struct {
	r     rune
	x     float32
	glyph faceGlyph
}

func (g textGlyph) maxX() float32 { return g.x + g.glyph.advance }

type textRow struct {
	glyphs                   []textGlyph
	y, width, height, ascent float32
}

type galley struct {
	rows          []textRow
	width, height float32
}

// layoutText wraps at wrapWidth points; math.Inf(1) never wraps.
func layoutText(face *fontFace, text string, wrapWidth float32) galley {
	var rows []textRow
	for _, paragraph := range strings.Split(text, "\n") {
		var glyphs []textGlyph
		cursor := float32(0)
		for _, r := range paragraph {
			g := face.glyph(r)
			glyphs = append(glyphs, textGlyph{r: r, x: cursor, glyph: g})
			cursor = roundPx(cursor + g.advance)
		}
		switch {
		case len(glyphs) == 0:
			rows = append(rows, textRow{height: face.rowHeight})
		case glyphs[len(glyphs)-1].maxX() <= wrapWidth+0.5:
			rows = append(rows, textRow{glyphs: glyphs, width: glyphs[len(glyphs)-1].maxX()})
		default:
			rows = lineBreak(rows, glyphs, wrapWidth+0.5)
		}
	}
	g := galley{}
	cursorY := float32(0)
	for i := range rows {
		row := &rows[i]
		height := row.height
		if len(row.glyphs) > 0 {
			height = max(height, face.rowHeight)
		}
		height = roundPx(height)
		// Labels are centred vertically (egui's default override_text_valign).
		row.ascent = roundPx(face.ascent + 0.5*(height-face.rowHeight))
		row.y, row.height = cursorY, height
		cursorY = roundPx(cursorY + height)
		g.width = max(g.width, row.width)
		g.height = max(g.height, row.y+row.height)
	}
	exceeds := g.width > wrapWidth+1
	g.width, g.height = roundUI(g.width), roundUI(g.height)
	if !exceeds {
		g.width = float32(math.Floor(float64(min(g.width, wrapWidth)*32))) / 32
	}
	g.rows = rows
	return g
}

type breakCandidates struct{ space, dash, punctuation, any int }

func (c *breakCandidates) add(i int, r rune) {
	switch {
	case unicode.IsSpace(r) && r != '\u00a0':
		c.space = i
	case r == '-':
		c.dash = i
	case r < 0x80 && unicode.IsPunct(r) || r < 0x80 && unicode.IsSymbol(r):
		c.punctuation = i
	}
	c.any = i
}

func (c *breakCandidates) best() int {
	for _, i := range []int{c.space, c.dash, c.punctuation, c.any} {
		if i >= 0 {
			return i
		}
	}
	return -1
}

func (c *breakCandidates) forgetBefore(index int) {
	for _, i := range []*int{&c.space, &c.dash, &c.punctuation, &c.any} {
		if *i < index {
			*i = -1
		}
	}
}

func shiftedRow(glyphs []textGlyph, dx float32) textRow {
	row := textRow{glyphs: make([]textGlyph, len(glyphs))}
	for i, g := range glyphs {
		g.x -= dx
		row.glyphs[i] = g
	}
	row.width = row.glyphs[len(glyphs)-1].maxX()
	return row
}

func lineBreak(rows []textRow, glyphs []textGlyph, wrapWidth float32) []textRow {
	candidates := breakCandidates{-1, -1, -1, -1}
	startX, start := float32(0), 0
	for i, g := range glyphs {
		if wrapWidth < g.maxX()-startX {
			if last := candidates.best(); last >= 0 {
				rows = append(rows, shiftedRow(glyphs[start:last+1], startX))
				start = last + 1
				startX = glyphs[start].x
				candidates.forgetBefore(start)
			}
		}
		candidates.add(i, g.r)
	}
	if start < len(glyphs) {
		rows = append(rows, shiftedRow(glyphs[start:], startX))
	}
	return rows
}

// text paints a galley with its top left at pos.
func (p *uiPainter) text(pos pt, g galley, color rgba) {
	pos = pt{roundPx(pos.X), roundPx(pos.Y)}
	du, dv := 1/float32(p.font.Width), 1/float32(p.font.Height)
	for _, row := range g.rows {
		for _, tg := range row.glyphs {
			gl := tg.glyph
			if gl.w == 0 {
				continue
			}
			lt := pos.add(pt{roundPx(tg.x + gl.offset.X), row.y + roundPx(row.ascent+gl.offset.Y)})
			rb := lt.add(pt{float32(gl.w), float32(gl.h)})
			uv0 := [2]float32{float32(gl.ax) * du, float32(gl.ay) * dv}
			uv1 := [2]float32{float32(gl.ax+gl.w) * du, float32(gl.ay+gl.h) * dv}
			base := uint32(len(p.Vertices))
			p.Indices = append(p.Indices, base, base+1, base+2, base+2, base+1, base+3)
			p.Vertices = append(p.Vertices,
				UIVertex{Pos: [2]float32{lt.X, lt.Y}, UV: uv0, Color: color},
				UIVertex{Pos: [2]float32{rb.X, lt.Y}, UV: [2]float32{uv1[0], uv0[1]}, Color: color},
				UIVertex{Pos: [2]float32{lt.X, rb.Y}, UV: [2]float32{uv0[0], uv1[1]}, Color: color},
				UIVertex{Pos: [2]float32{rb.X, rb.Y}, UV: uv1, Color: color},
			)
		}
	}
}
