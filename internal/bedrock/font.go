package bedrock

import (
	"fmt"
	"image"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A bitmap font of this project's own: five by seven pixels for each printable
// character from the space on, a row in two digits, the left pixel highest.
const fontRows = "" +
	"00000000000000" + "04040404040004" + "0a0a0a00000000" + "0a0a1f0a1f0a0a" + "040f140e051e04" + "18190204081303" + "0c12140815120d" + "04040800000000" +
	"02040808080402" + "08040202020408" + "0004150e150400" + "0004041f040400" + "000000000c0408" + "0000001f000000" + "00000000000c0c" + "00010204081000" +
	"0e11131519110e" + "040c040404040e" + "0e11010204081f" + "1f02040201110e" + "02060a121f0202" + "1f101e0101110e" + "0608101e11110e" + "1f010204080808" +
	"0e11110e11110e" + "0e11110f01020c" + "000c0c000c0c00" + "000c0c000c0408" + "02040810080402" + "00001f001f0000" + "08040201020408" + "0e110102040004" +
	"0e11010d15150e" + "0e1111111f1111" + "1e11111e11111e" + "0e11101010110e" + "1c12111111121c" + "1f10101e10101f" + "1f10101e101010" + "0e11101711110f" +
	"1111111f111111" + "0e04040404040e" + "0702020202120c" + "11121418141211" + "1010101010101f" + "111b1515111111" + "11111915131111" + "0e11111111110e" +
	"1e11111e101010" + "0e11111115120d" + "1e11111e141211" + "0f10100e01011e" + "1f040404040404" + "1111111111110e" + "11111111110a04" + "1111111515150a" +
	"11110a040a1111" + "1111110a040404" + "1f01020408101f" + "0e08080808080e" + "00100804020100" + "0e02020202020e" + "040a1100000000" + "0000000000001f" +
	"08040200000000" + "00000e010f110f" + "1010161911111e" + "00000e1010110e" + "01010d1311110f" + "00000e111f100e" + "0609081c080808" + "000f11110f010e" +
	"10101619111111" + "04000c0404040e" + "0200060202120c" + "10101214181412" + "0c04040404040e" + "00001a15151111" + "00001619111111" + "00000e1111110e" +
	"00001e111e1010" + "00000d130f0101" + "00001619101010" + "00000e100e011e" + "08081c08080906" + "0000111111130d" + "00001111110a04" + "0000111115150a" +
	"0000110a040a11" + "000011110f010e" + "00001f0204081f" + "02040408040402" + "04040404040404" + "08040402040408" + "00000815020000"

// Letters with marks are drawn without them, and some signs as their nearest one.
var plainRunes = func() map[rune]rune {
	out := map[rune]rune{}
	for _, set := range []string{"AÀÁÂÃÄÅĀĂĄ", "CÇĆĈĊČ", "DÐĎĐ", "EÈÉÊËĒĔĖĘĚ", "GĜĞĠĢ", "HĤĦ", "IÌÍÎÏĨĪĬĮİ", "JĴ", "KĶ", "LĹĻĽĿŁ", "NÑŃŅŇ", "OÒÓÔÕÖØŌŎŐ",
		"RŔŖŘ", "SŚŜŞŠ", "TŢŤŦ", "UÙÚÛÜŨŪŬŮŰŲ", "WŴ", "YÝŶŸ", "ZŹŻŽ", "aàáâãäåāăą", "cçćĉċč", "dðďđ", "eèéêëēĕėęě", "gĝğġģ", "hĥħ", "iìíîïĩīĭįı", "jĵ",
		"kķ", "lĺļľŀł", "nñńņň", "oòóôõöøōŏő", "rŕŗř", "sśŝşšß", "tţťŧ", "uùúûüũūŭůűų", "wŵ", "yýÿŷ", "zźżž", "-–—−", "'‘’", "\"“”„«»", ".·•…", "x×"} {
		runes := []rune(set)
		for _, r := range runes[1:] {
			out[r] = runes[0]
		}
	}
	return out
}()

const (
	glyphHeight = 8
	lineHeight  = 10
)

type glyph struct {
	rows  [7]uint8
	width int
	// A picture from a pack's sheet instead of rows.
	tex *image.NRGBA
	box image.Rectangle
}

var builtinGlyphs = func() [95]glyph {
	var out [95]glyph
	for i := range out {
		g := &out[i]
		used := uint8(0)
		for row := range 7 {
			var v uint8
			fmt.Sscanf(fontRows[i*14+row*2:i*14+row*2+2], "%02x", &v)
			g.rows[row] = v
			used |= v
		}
		if used == 0 {
			g.width = 3
			continue
		}
		// Narrow letters move to the left and take less room.
		for used&0x10 == 0 {
			used <<= 1
			for row := range g.rows {
				g.rows[row] <<= 1
			}
		}
		for g.width = 5; used&1 == 0; g.width-- {
			used >>= 1
		}
	}
	return out
}()

// The sign for a character that no font here has.
var boxGlyph = glyph{rows: [7]uint8{0x1e, 0x12, 0x12, 0x12, 0x12, 0x12, 0x1e}, width: 4}

// glyph finds a character. Packs bring sheets of 16 by 16 pictures, which
// servers use for icons in their texts.
func (a *assets) glyph(r rune) glyph {
	if r < ' ' {
		return glyph{width: 0}
	}
	if a != nil && r < 0x10000 {
		if g, ok := a.sheetGlyph(r); ok {
			return g
		}
	}
	if p, ok := plainRunes[r]; ok {
		r = p
	}
	if r == 0xa0 {
		r = ' '
	}
	if i := int(r - ' '); i < len(builtinGlyphs) {
		return builtinGlyphs[i]
	}
	return boxGlyph
}

func (a *assets) sheetGlyph(r rune) (glyph, bool) {
	page := int(r >> 8)
	sheet, known := a.fonts[page]
	if !known {
		name := fmt.Sprintf("font/glyph_%02x", page)
		if page == 0 {
			name = "font/default8"
		}
		if _, ok := a.packFile(name, ".png", ".tga"); ok {
			im, err := a.texture(name)
			if err != nil {
				a.problem("%v", err)
			}
			sheet = im
		}
		a.fonts[page] = sheet
	}
	if sheet == nil || sheet.Rect.Dx() < 16 || sheet.Rect.Dy() < 16 {
		return glyph{}, false
	}
	w, h := sheet.Rect.Dx()/16, sheet.Rect.Dy()/16
	cell := image.Rect(0, 0, w, h).Add(sheet.Rect.Min).Add(image.Pt(int(r&15)*w, int(r>>4&15)*h))
	last := -1
	for y := cell.Min.Y; y < cell.Max.Y; y++ {
		for x := cell.Max.X - 1; x > cell.Min.X+last; x-- {
			if sheet.Pix[sheet.PixOffset(x, y)+3] > 0 {
				last = x - cell.Min.X
				break
			}
		}
	}
	if last < 0 {
		if r == ' ' {
			return glyph{width: 3}, true
		}
		return glyph{}, page != 0
	}
	cell.Max.X = cell.Min.X + last + 1
	// A cell is as high as a line, whatever its resolution.
	return glyph{tex: sheet, box: cell, width: max(1, (last+1)*glyphHeight/h)}, true
}

// The colours of formatting codes.
var textColors = map[rune]uint32{'0': 0x000000, '1': 0x0000aa, '2': 0x00aa00, '3': 0x00aaaa, '4': 0xaa0000, '5': 0xaa00aa, '6': 0xffaa00, '7': 0xc6c6c6,
	'8': 0x555555, '9': 0x5555ff, 'a': 0x55ff55, 'b': 0x55ffff, 'c': 0xff5555, 'd': 0xff55ff, 'e': 0xffff55, 'f': 0xffffff, 'g': 0xddd605,
	'h': 0xe3d4d1, 'i': 0xcecaca, 'j': 0x443a3b, 'm': 0x971607, 'n': 0xb4684d, 'p': 0xdeb12d, 'q': 0x119f36, 's': 0x2cbaa8, 't': 0x21497b, 'u': 0x9a5cc6, 'v': 0xeb7114}

type styled struct {
	r           rune
	color       uint32
	set         bool
	bold, slant bool
	scramble    bool
}

const (
	maxTextRunes = 8192
	maxTextLines = 256
)

// styledLines splits a text into lines of characters with their looks.
func styledLines(text string) [][]styled {
	var lines [][]styled
	var line []styled
	style := styled{}
	count := 0
	for len(text) > 0 && count < maxTextRunes && len(lines) < maxTextLines {
		r, size := utf8.DecodeRuneInString(text)
		text = text[size:]
		if r == '\u00a7' && len(text) > 0 {
			code, size := utf8.DecodeRuneInString(text)
			text = text[size:]
			switch c := code | 0x20; {
			case c == 'r':
				style = styled{}
			case c == 'l':
				style.bold = true
			case c == 'o':
				style.slant = true
			case c == 'k':
				style.scramble = true
			default:
				if code >= '0' && code <= '9' {
					c = code
				}
				if color, ok := textColors[c]; ok {
					style = styled{color: color, set: true}
				}
			}
			continue
		}
		if r == '\n' {
			lines, line = append(lines, line), nil
			continue
		}
		style.r = r
		line = append(line, style)
		count++
	}
	return append(lines, line)
}

// plainText is a text without its formatting codes.
func plainText(text string) string {
	if !strings.ContainsRune(text, '\u00a7') {
		return text
	}
	var b strings.Builder
	skip := false
	for _, r := range text {
		switch {
		case skip:
			skip = false
		case r == '\u00a7':
			skip = true
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (a *assets) lineWidth(line []styled) int {
	w := 0
	for _, c := range line {
		w += a.glyph(c.r).width + 1
		if c.bold {
			w++
		}
	}
	return max(0, w-1)
}

// wrap breaks lines at spaces so that none is wider than width.
func (a *assets) wrap(lines [][]styled, width int) [][]styled {
	var out [][]styled
	for _, line := range lines {
		for a.lineWidth(line) > width && len(out) < maxTextLines {
			used, cut, space := 0, 0, -1
			for i, c := range line {
				used += a.glyph(c.r).width + 1
				if used > width+1 {
					break
				}
				cut = i + 1
				if c.r == ' ' {
					space = i
				}
			}
			if space > 0 {
				out, line = append(out, line[:space]), line[space+1:]
				continue
			}
			cut = max(1, cut)
			out, line = append(out, line[:cut]), line[cut:]
		}
		out = append(out, line)
	}
	return out
}

// canvas draws the overlay in units of its own, which are several pixels on a
// large picture.
type canvas struct {
	im    *image.RGBA
	scale int
	w, h  int
	a     *assets
	tick  uint64
	alpha float64
	// idle is for measuring: nothing is drawn.
	idle bool
}

func (c canvas) blank() *canvas { c.idle = true; return &c }

// roomFor is a canvas with smaller letters when something is too tall for this
// one, as nothing scrolls here.
func (c *canvas) roomFor(tall func(*canvas) int) *canvas {
	for c.scale > 1 && tall(c.blank()) > c.h {
		next := *c
		next.scale--
		next.w, next.h = c.im.Rect.Dx()/next.scale, c.im.Rect.Dy()/next.scale
		c = &next
	}
	return c
}

// stack draws n things below each other as far as there is room, says how many
// are left, and gives where it ended.
func (c *canvas) stack(n, x, y, w, bottom int, draw func(c *canvas, i, y int) int) int {
	for i := range n {
		rest := 0
		if i+1 < n {
			rest = lineHeight
		}
		if !c.idle && y+draw(c.blank(), i, y)+rest > bottom {
			c.text("... "+strconv.Itoa(n-i)+" more", x+w/2, min(y, bottom-lineHeight), 1, 0xb0b0b0, 1, .5, false)
			return bottom
		}
		y += draw(c, i, y) + 3
	}
	return y
}

func newCanvas(im *image.RGBA, a *assets, tick uint64) *canvas {
	scale := max(1, min(im.Rect.Dx()/320, im.Rect.Dy()/180))
	if im.Rect.Dy() >= 540 {
		scale = max(1, im.Rect.Dy()/270)
	}
	return &canvas{im: im, scale: scale, w: im.Rect.Dx() / scale, h: im.Rect.Dy() / scale, a: a, tick: tick, alpha: 1}
}

func (c *canvas) pixel(x, y int, color [3]uint8, alpha float64) {
	if x < 0 || y < 0 || x >= c.im.Rect.Dx() || y >= c.im.Rect.Dy() {
		return
	}
	mix(c.im.Pix[c.im.PixOffset(x, y):], color, alpha*c.alpha, false)
}

func rgb8(c uint32) [3]uint8 { return [3]uint8{uint8(c >> 16), uint8(c >> 8), uint8(c)} }

func (c *canvas) rect(x, y, w, h int, color uint32, alpha float64) {
	if c.idle {
		return
	}
	k := c.scale
	for py := max(0, y*k); py < min(c.im.Rect.Dy(), (y+h)*k); py++ {
		for px := max(0, x*k); px < min(c.im.Rect.Dx(), (x+w)*k); px++ {
			c.pixel(px, py, rgb8(color), alpha)
		}
	}
}

func (c *canvas) frame(x, y, w, h int, color uint32, alpha float64) {
	c.rect(x, y, w, 1, color, alpha)
	c.rect(x, y+h-1, w, 1, color, alpha)
	c.rect(x, y+1, 1, h-2, color, alpha)
	c.rect(x+w-1, y+1, 1, h-2, color, alpha)
}

func (c *canvas) width(text string) int {
	w := 0
	for _, line := range styledLines(text) {
		w = max(w, c.a.lineWidth(line))
	}
	return w
}

// line draws one line with its top left at a place, size times as large.
func (c *canvas) line(line []styled, x, y, size int, color uint32, alpha float64, shadow bool) {
	if c.idle {
		return
	}
	k := c.scale * size
	px0, py0 := x*c.scale, y*c.scale
	for i, s := range line {
		g := c.a.glyph(s.r)
		if s.scramble && g.tex == nil && s.r != ' ' {
			// Scrambled letters change every few ticks.
			g = builtinGlyphs[1+(uint64(i)*31+c.tick/2*17+uint64(s.r))%94]
		}
		ink := color
		if s.set {
			ink = s.color
		}
		if shadow {
			c.glyph(g, s, px0+k, py0+k, k, ink>>2&0x3f3f3f, alpha, true)
		}
		c.glyph(g, s, px0, py0, k, ink, alpha, false)
		px0 += (g.width + 1) * k
		if s.bold {
			px0 += k
		}
	}
}

func (c *canvas) glyph(g glyph, s styled, x, y, k int, color uint32, alpha float64, shadow bool) {
	if g.tex != nil {
		w, h := g.width*k, glyphHeight*k
		tint := rgb8(color)
		for py := range h {
			for px := range w {
				o := g.tex.PixOffset(g.box.Min.X+px*g.box.Dx()/w, g.box.Min.Y+py*g.box.Dy()/h)
				t := g.tex.Pix[o : o+4]
				if t[3] == 0 {
					continue
				}
				c.pixel(x+px, y+py, [3]uint8{uint8(int(t[0]) * int(tint[0]) / 255), uint8(int(t[1]) * int(tint[1]) / 255), uint8(int(t[2]) * int(tint[2]) / 255)},
					alpha*float64(t[3])/255)
			}
		}
		return
	}
	for row, bits := range g.rows {
		lean := 0
		if s.slant {
			lean = (6 - row) * k / 3
		}
		for col := range 5 {
			if bits&(0x10>>col) == 0 {
				continue
			}
			wide := k
			if s.bold {
				wide = 2 * k
			}
			for py := range k {
				for px := range wide {
					c.pixel(x+col*k+px+lean, y+row*k+py, rgb8(color), alpha)
				}
			}
		}
	}
}

// text draws lines from the top left. align moves each to the middle (.5) or
// the right (1) of the place.
func (c *canvas) text(text string, x, y, size int, color uint32, alpha, align float64, shadow bool) int {
	lines := styledLines(text)
	for i, line := range lines {
		c.line(line, x-int(float64(c.a.lineWidth(line)*size)*align), y+i*lineHeight*size, size, color, alpha, shadow)
	}
	return len(lines) * lineHeight * size
}

// paragraph wraps a text to a width and draws at most so many lines of it.
func (c *canvas) paragraph(text string, x, y, width, lines int, color uint32, alpha float64) int {
	all := c.a.wrap(styledLines(text), width)
	for i, line := range all[:min(len(all), lines)] {
		c.line(line, x, y+i*lineHeight, 1, color, alpha, false)
	}
	return min(len(all), lines) * lineHeight
}

// picture draws part of a texture, in shares of its size.
func (c *canvas) picture(im *image.NRGBA, u0, v0, u1, v1 float64, x, y, w, h int, tint uint32, alpha float64) {
	if im == nil || c.idle {
		return
	}
	k := c.scale
	iw, ih := float64(im.Rect.Dx()), float64(im.Rect.Dy())
	t := rgb8(tint)
	for py := max(0, y*k); py < min(c.im.Rect.Dy(), (y+h)*k); py++ {
		for px := max(0, x*k); px < min(c.im.Rect.Dx(), (x+w)*k); px++ {
			fx, fy := (float64(px-x*k)+.5)/float64(w*k), (float64(py-y*k)+.5)/float64(h*k)
			tx := min(im.Rect.Dx()-1, max(0, int((u0+(u1-u0)*fx)*iw)))
			ty := min(im.Rect.Dy()-1, max(0, int((v0+(v1-v0)*fy)*ih)))
			p := im.Pix[im.PixOffset(im.Rect.Min.X+tx, im.Rect.Min.Y+ty):]
			if p[3] == 0 {
				continue
			}
			c.pixel(px, py, [3]uint8{uint8(int(p[0]) * int(t[0]) / 255), uint8(int(p[1]) * int(t[1]) / 255), uint8(int(p[2]) * int(t[2]) / 255)}, alpha*float64(p[3])/255)
		}
	}
}

type textKey struct {
	text  string
	color uint32
	gap   int
	tick  uint64
}

// textImage draws a text on a clear picture, for texts that stand in the world.
// Every line is centred.
func (a *assets) textImage(text string, color uint32, gap int, tick uint64) *image.NRGBA {
	key := textKey{text: clip(text, 4096), color: color, gap: gap}
	if strings.Contains(text, "\u00a7k") {
		key.tick = tick / 2
	}
	if a != nil {
		if im, ok := a.texts[key]; ok {
			return im
		}
	}
	lines := styledLines(key.text)
	lines = lines[:min(len(lines), 64)]
	w := 1
	for _, line := range lines {
		w = max(w, min(2048, a.lineWidth(line)))
	}
	h := len(lines)*(glyphHeight+gap) - gap
	over := image.NewRGBA(image.Rect(0, 0, w, h))
	c := &canvas{im: over, scale: 1, w: w, h: h, a: a, tick: tick, alpha: 1}
	out := image.NewNRGBA(over.Rect)
	for i, line := range lines {
		c.line(line, (w-a.lineWidth(line))/2, i*(glyphHeight+gap), 1, color, 1, false)
	}
	// The ink is drawn twice, on black and as a mask, to know where it is.
	mask := image.NewRGBA(over.Rect)
	c.im = mask
	for i, line := range lines {
		ink := make([]styled, len(line))
		for k, s := range line {
			s.set = false
			ink[k] = s
		}
		c.line(ink, (w-a.lineWidth(line))/2, i*(glyphHeight+gap), 1, 0xffffff, 1, false)
	}
	for o := 0; o < len(out.Pix); o += 4 {
		if alpha := max(mask.Pix[o], mask.Pix[o+1], mask.Pix[o+2]); alpha > 0 {
			for k := range 3 {
				out.Pix[o+k] = uint8(min(255, int(over.Pix[o+k])*255/int(alpha)))
			}
			out.Pix[o+3] = alpha
		}
	}
	if a != nil {
		if len(a.texts) > 512 {
			clear(a.texts)
		}
		a.texts[key] = out
	}
	return out
}
