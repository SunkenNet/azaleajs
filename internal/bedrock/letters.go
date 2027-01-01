package bedrock

import (
	"fmt"
	"image"
	"math"
	"math/bits"
	"slices"
	"strings"
)

// The client writes with two kinds of letters. Its default font is one sheet of
// 256 signs. A text with any other character is written with the pages
// font/glyph_XX.png instead, which have thinner letters. Widths are those of the
// client, and the pictures come from packs. Where no pack has them, letters of
// this project's own stand in.

// sheetSigns are the characters of the default font, sixteen to a row.
const sheetSigns = "ÀÁÂÈÊËÍÓÔÕÚßãõğİ" + "ıŒœŞşŴŵžȇ§©™®\x1d\x1e\x1f" + " !\"#$%&'()*+,-./" + "0123456789:;<=>?" +
	"@ABCDEFGHIJKLMNO" + "PQRSTUVWXYZ[\\]^_" + "`abcdefghijklmno" + "pqrstuvwxyz{|}~\x7f" +
	"ÇüéâäàåçêëèïîìÄÅ" + "ÉæÆôöòûùÿÖÜø£Ø×ƒ" + "áíóúñÑªº¿\x01¬½¼¡«»" + "░▒▓│┤╡╢╖╕╣║╗╝╜╛┐" +
	"└┴┬├─┼╞╟╚╔╩╦╠═╬╧" + "╨╤╥╙╘╒╓╫╪┘┌█▄▌▐▀" + "αβΓπΣσμτΦΘΩδ∞∅∈∩" + "≡±≥≤⌠⌡÷≈°∙·√ⁿ²■\u00a0"

// sheetAdvance is how far each of them moves the pen: its width and a gap of one.
const sheetAdvance = "4666664666666664" + "4676666666999111" + "4246666244462626" + "6666666666225656" +
	"7666666664666666" + "6666666666646466" + "3666665662653666" + "6666466666642476" +
	"6666666666646366" + "6666666666666646" + "6366666666666266" + "8996668868888866" +
	"9999999999999999" + "9999999996999599" + "8778788878878967" + "6666967876697674"

var sheetIndex = func() map[rune]int {
	out := map[rune]int{}
	i := 0
	for _, r := range sheetSigns {
		out[r] = i
		i++
	}
	return out
}()

// pageInk is how wide the letters from ! on are on the client's page of Latin
// letters, whose pixels are half as large.
const pageInk = "15677713377242665666666662256566666666665766666" +
	"67667676676363673666665665565766666656676664147"

// capitalInk is the same for its small capitals, from A on.
const capitalInk = "56665566555656666667666676"

// A sign is a character as the client draws it, in pixels of the interface at
// the normal size of a text.
type sign struct {
	tex *image.NRGBA
	// ink is what of the texture is drawn, and unit the size of its pixels.
	ink  image.Rectangle
	unit float64
	// x and y are where it is from the pen and from the top of the letters.
	x, y    float64
	advance float64
}

type signKey struct {
	r     rune
	pages bool
}

const (
	spaceAdvance = 4
	// A page is half as large as its pictures, and its letters begin after half
	// of a pixel.
	pageUnit = .5
	pageGap  = 1
)

func privateRune(r rune) bool { return r >= 0xe000 && r <= 0xf8ff }

// needsPages tells whether a character is not in the default font. The icons of
// the private pages go with either.
func needsPages(r rune) bool {
	if r <= ' ' || privateRune(r) {
		return false
	}
	_, ok := sheetIndex[r]
	return !ok
}

func (a *assets) sign(r rune, pages bool) sign {
	switch {
	case r == ' ' || r == 0xa0:
		return sign{advance: spaceAdvance}
	case r >= 0x1d && r <= 0x1f:
		return sign{advance: 1}
	case r < ' ' || r == 0x7f:
		return sign{}
	case r > 0xffff:
		// The client has no pages beyond, whatever a pack brings.
		return unknownSign
	}
	if a == nil {
		return inCell(findSign(nil, r, pages), r)
	}
	key := signKey{r, pages}
	out, ok := a.signs[key]
	if !ok {
		out = inCell(findSign(a, r, pages), r)
		a.signs[key] = out
	}
	return out
}

// inCell gives a character of the Chinese, Japanese and Korean blocks its cell.
// The client has eight pixels for each, however wide its picture is, and draws
// it in the middle of them.
func inCell(g sign, r rune) sign {
	if g.tex != nil && (r >= 0x2e80 && r < 0xa000 || r >= 0xac00 && r < 0xd7b0 || r >= 0xf900 && r < 0xfb00 || r >= 0xff00 && r < 0xfff0) {
		g.x, g.advance = (glyphHeight-float64(g.ink.Dx())*g.unit)/2, glyphHeight
	}
	return g
}

func findSign(a *assets, r rune, pages bool) sign {
	if !pages && !privateRune(r) {
		i, ok := sheetIndex[r]
		if !ok {
			return unknownSign
		}
		if sheet := a.fontSheet(-1); sheet != nil {
			if out, ok := cellSign(sheet, i, false); ok {
				out.unit = glyphHeight / float64(sheet.Rect.Dy()/16)
				out.advance = float64(out.ink.Dx())*out.unit + 1
				return out
			}
		}
		return sign{tex: ownSheet, ink: image.Rect(i%16*8, i/16*8, i%16*8+8, i/16*8+8), unit: 1, advance: float64(sheetAdvance[i] - '0')}
	}
	page := int(r >> 8)
	if sheet := a.fontSheet(page); sheet != nil {
		out, ok := cellSign(sheet, int(r&255), true)
		if !ok {
			// An empty cell shows nothing.
			return sign{advance: 1}
		}
		out.unit, out.x = pageUnit, pageUnit
		if privateRune(r) {
			// Icons have their full size, with the middle of the cell in the
			// middle of a letter.
			out.unit = 1
			out.y = glyphHeight/2 - float64(out.ink.Dy())/2
		}
		out.advance = float64(out.ink.Dx())*out.unit + pageGap
		return out
	}
	if !privateRune(r) {
		if out, ok := ownPageSign(r); ok {
			return out
		}
		if a != nil {
			a.problem("no pack here has font/glyph_%02X.png, so its characters are drawn as boxes", page)
		}
	}
	return unknownSign
}

// fontSheet is a page of letters, or with -1 the default font. It is nil when no
// pack has it.
func (a *assets) fontSheet(page int) *image.NRGBA {
	if a == nil {
		return nil
	}
	sheet, known := a.fonts[page]
	if known {
		return sheet
	}
	name := fmt.Sprintf("font/glyph_%02x", page)
	if page < 0 {
		name = "font/default8"
	}
	if _, ok := a.packFile(name, ".png", ".tga"); ok {
		im, err := a.texture(name)
		if err != nil {
			a.problem("%v", err)
		} else if im.Rect.Dx() >= 16 && im.Rect.Dy() >= 16 {
			sheet = im
		}
	}
	a.fonts[page] = sheet
	return sheet
}

// cellSign takes one of the 16 by 16 cells of a sheet as far as its ink goes. It
// begins where the ink does, if trim says so.
func cellSign(sheet *image.NRGBA, i int, trim bool) (sign, bool) {
	w, h := sheet.Rect.Dx()/16, sheet.Rect.Dy()/16
	cell := image.Rect(0, 0, w, h).Add(sheet.Rect.Min).Add(image.Pt(i%16*w, i/16*h))
	first, last := w, -1
	for y := cell.Min.Y; y < cell.Max.Y; y++ {
		row := sheet.Pix[sheet.PixOffset(cell.Min.X, y):]
		for x := range w {
			if row[x*4+3] > 0 {
				first, last = min(first, x), max(last, x)
			}
		}
	}
	if last < 0 {
		return sign{}, false
	}
	if !trim {
		first = 0
	}
	cell.Min.X, cell.Max.X = cell.Min.X+first, cell.Min.X+last+1
	return sign{tex: sheet, ink: cell}, true
}

func setInk(im *image.NRGBA, x, y int) {
	if image.Pt(x, y).In(im.Rect) {
		copy(im.Pix[im.PixOffset(x, y):], []uint8{255, 255, 255, 255})
	}
}

// boxArms are the directions that the lines of frames go to: up 1, down 2,
// left 4, right 8.
var boxArms = map[rune]int{'│': 3, '┤': 7, '╡': 7, '╢': 7, '╖': 6, '╕': 6, '╣': 7, '║': 3, '╗': 6, '╝': 5, '╜': 5, '╛': 5, '┐': 6, '└': 9, '┴': 13, '┬': 14, '├': 11,
	'─': 12, '┼': 15, '╞': 11, '╟': 11, '╚': 9, '╔': 10, '╩': 13, '╦': 14, '╠': 11, '═': 12, '╬': 15, '╧': 13, '╨': 13, '╤': 14, '╥': 14, '╙': 9, '╘': 9, '╒': 10, '╓': 10,
	'╫': 15, '╪': 15, '┘': 5, '┌': 10}

// blockInk tells for blocks of ink whether a pixel of their eight by eight is set.
var blockInk = map[rune]func(x, y int) bool{
	'█': func(x, y int) bool { return true }, '▄': func(x, y int) bool { return y > 3 }, '▀': func(x, y int) bool { return y < 4 },
	'▌': func(x, y int) bool { return x < 4 }, '▐': func(x, y int) bool { return x > 3 },
	'░': func(x, y int) bool { return (x+2*y)%4 == 0 && y%2 == 0 }, '▒': func(x, y int) bool { return (x+y)%2 == 0 }, '▓': func(x, y int) bool { return (x+2*y)%4 != 0 },
	'■': func(x, y int) bool { return x < 6 && y > 0 && y < 7 }, '±': func(x, y int) bool { return x < 5 && (y == 2 || y == 6 || x == 2 && y < 5) },
	'°': func(x, y int) bool { return x < 4 && y < 4 && (x == 0 || x == 3) != (y == 0 || y == 3) },
}

// ownSheet has this project's letters in the order of the default font.
var ownSheet = func() *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for r, i := range sheetIndex {
		x0, y0 := i%16*8, i/16*8
		if arms := boxArms[r]; arms != 0 {
			for k := range 8 {
				for side := 3; side <= 4; side++ {
					if k < 4 && arms&1 != 0 || k > 3 && arms&2 != 0 {
						setInk(im, x0+side, y0+k)
					}
					if k < 4 && arms&4 != 0 || k > 3 && arms&8 != 0 {
						setInk(im, x0+k, y0+side)
					}
				}
			}
			continue
		}
		if ink := blockInk[r]; ink != nil {
			for k := range 64 {
				if ink(k%8, k/8) {
					setInk(im, x0+k%8, y0+k/8)
				}
			}
			continue
		}
		rows, ok := ownRows(r)
		used := uint8(0)
		for _, row := range rows {
			used |= row
		}
		if !ok || used == 0 {
			continue
		}
		// A letter stands in the middle of the width that the client gives it.
		lead, ink := bits.LeadingZeros8(used<<3), bits.Len8(used)-bits.TrailingZeros8(used)
		shift := max(0, int(sheetAdvance[i]-'1')-ink)/2 - lead
		for y, row := range rows {
			for x := range 5 {
				if row&(0x10>>x) != 0 {
					setInk(im, x0+x+shift, y0+y)
				}
			}
		}
	}
	return im
}()

// ownRows are the eight rows of a letter, or of the one most like it.
func ownRows(r rune) ([8]uint8, bool) {
	if p, ok := plainRunes[r]; ok {
		r = p
	}
	i := int(r - ' ')
	if i < 0 || i >= len(builtinRows) {
		return [8]uint8{}, false
	}
	return builtinRows[i], true
}

const smallCapitals = "ᴀʙᴄᴅᴇꜰɢʜɪᴊᴋʟᴍɴᴏᴘꞯʀꜱᴛᴜᴠᴡxʏᴢ"

// thinShapes are the narrow ones, which cannot be had by stretching.
var thinShapes = map[rune]struct {
	top  int
	rows string
}{
	'!': {4, "# # # # # # # . . #"}, '|': {2, "# # # # # # # # # # # # # #"}, '\'': {4, "# # #"}, '"': {4, "#..# #..# #..#"}, '-': {9, "####"},
	'.': {12, "## ##"}, ',': {12, "## ## .# #."}, ':': {6, "## ## .. .. .. .. ## ##"}, ';': {6, "## ## .. .. .. .. ## ## .# #."},
	'(': {4, "..# .#. .#. #.. #.. #.. #.. .#. .#. ..#"}, ')': {4, "#.. .#. .#. ..# ..# ..# ..# .#. .#. #.."},
	'[': {4, "### #.. #.. #.. #.. #.. #.. #.. #.. ###"}, ']': {4, "### ..# ..# ..# ..# ..# ..# ..# ..# ###"},
	'i': {3, "..#.. ..... ..... ###.. ..#.. ..#.. ..#.. ..#.. ..#.. ..#.. #####"}, 'l': {3, "###.. ..#.. ..#.. ..#.. ..#.. ..#.. ..#.. ..#.. ..#.. ..#.. #####"},
	'I': {4, "##### ..#.. ..#.. ..#.. ..#.. ..#.. ..#.. ..#.. ..#.. #####"}, '1': {4, "..#.. .##.. #.#.. ..#.. ..#.. ..#.. ..#.. ..#.. ..#.. #####"},
	't': {4, ".#... .#... ##### .#... .#... .#... .#... .#... .#..# ..##."}, 'f': {3, "..### .#... .#... ####. .#... .#... .#... .#... .#... .#... .#..."},
	'j': {3, "...#. ..... ..... ..##. ...#. ...#. ...#. ...#. ...#. ...#. ...#. #..#. .##.."},
}

// stretch makes more rows of a letter by repeating those with the least ink, so
// that its lines stay thin.
func stretch(rows []uint8, n int) []uint8 {
	times := make([]int, len(rows))
	for i := range times {
		times[i] = 1
	}
	for have := len(rows); have < n; have++ {
		least, best := math.MaxInt, 0
		for i, row := range rows {
			ink := bits.OnesCount8(row)
			if ink == 0 {
				ink = 6
			}
			if cost := 8*times[i] + ink; cost < least {
				least, best = cost, i
			}
		}
		times[best]++
	}
	var out []uint8
	for i, bits := range rows {
		for range times[i] {
			out = append(out, bits)
		}
	}
	return out
}

// pageRows tells which of its rows a letter has, how many they become on a page
// and where they begin there.
func pageRows(r rune) (from, to, rows, top int) {
	switch {
	case strings.ContainsRune("acemnorsuvwxz", r):
		return 2, 7, 8, 6
	case strings.ContainsRune("bdfhiklt", r):
		return 0, 7, 11, 3
	case strings.ContainsRune("gpqy,", r):
		return 2, 8, 10, 6
	case strings.ContainsRune("j;", r):
		return 0, 8, 13, 3
	}
	return 0, 7, 10, 4
}

// ownPages are the same letters thinner and taller, as the pages have them: the
// printable ones, and after them the small capitals.
var ownPages = func() *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	draw := func(cell int, r rune, width, from, to, rows, top int) {
		shape, _ := ownRows(r)
		used := uint8(0)
		for _, bits := range shape {
			used |= bits
		}
		own := 5
		for own > 1 && used&1 == 0 {
			used >>= 1
			own--
		}
		for y, bits := range stretch(shape[from:to], rows) {
			for x := range width {
				at := x
				if width > 1 {
					at = (2*x*(own-1) + width - 1) / (2 * (width - 1))
				}
				if bits&(0x10>>at) != 0 {
					setInk(im, cell%16*16+x, cell/16*16+top+y)
				}
			}
		}
	}
	for i := range pageInk {
		r := rune('!' + i)
		if shape, ok := thinShapes[r]; ok {
			for y, row := range strings.Fields(shape.rows) {
				for x := range row {
					if row[x] == '#' {
						setInk(im, (i+1)%16*16+x, (i+1)/16*16+shape.top+y)
					}
				}
			}
			continue
		}
		from, to, rows, top := pageRows(r)
		draw(i+1, r, int(pageInk[i]-'0'), from, to, rows, top)
	}
	for i := range capitalInk {
		draw(len(pageInk)+1+i, rune('A'+i), int(capitalInk[i]-'0'), 0, 7, 8, 6)
	}
	return im
}()

var capitalOf = func() map[rune]int {
	out := map[rune]int{'ǫ': 'Q' - 'A'}
	for i, r := range []rune(smallCapitals) {
		if r > 0x7f {
			out[r] = i
		}
	}
	return out
}()

func ownPageSign(r rune) (sign, bool) {
	cell, width := 0, 0
	if i, ok := capitalOf[r]; ok {
		cell, width = len(pageInk)+1+i, int(capitalInk[i]-'0')
	} else {
		if p, ok := plainRunes[r]; ok {
			r = p
		}
		i := int(r - '!')
		if i < 0 || i >= len(pageInk) {
			return ownFrame(r)
		}
		cell, width = i+1, int(pageInk[i]-'0')
	}
	at := image.Pt(cell%16*16, cell/16*16)
	return sign{tex: ownPages, ink: image.Rectangle{at, at.Add(image.Pt(width, 16))}, unit: pageUnit, x: pageUnit, advance: float64(width)*pageUnit + pageGap}, true
}

// ownFrame gives the lines and blocks of the default font the size of a page's.
func ownFrame(r rune) (sign, bool) {
	i, ok := sheetIndex[r]
	if !ok || boxArms[r] == 0 && blockInk[r] == nil {
		return sign{}, false
	}
	out := sign{tex: ownSheet, unit: 1, advance: float64(sheetAdvance[i] - '0')}
	out.ink = image.Rect(i%16*8, i/16*8, i%16*8+8, i/16*8+8)
	if r == '│' {
		// The page has it as one thin line.
		out.ink = image.Rect(i%16*8+3, i/16*8, i%16*8+4, i/16*8+8)
		out.unit, out.x, out.advance = pageUnit, pageUnit, pageUnit+pageGap
		out.tex = tallLine
		out.ink = tallLine.Rect
	}
	return out, true
}

var tallLine = func() *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 1, 16))
	for y := range 16 {
		setInk(im, 0, y)
	}
	return im
}()

// unknownSign is what the client shows for a character that it has no picture
// of: a box with a question mark cut out of it.
var unknownSign = func() sign {
	rows := strings.Fields("###### ##..## #.##.# ####.# ###.## ##.### ##.### ###### ##.### ###### ######")
	im := image.NewNRGBA(image.Rect(0, 0, 6, 16))
	for y, row := range rows {
		for x := range row {
			if row[x] == '#' {
				setInk(im, x, 3+y)
			}
		}
	}
	return sign{tex: im, ink: im.Rect, unit: pageUnit, x: pageUnit, advance: 6*pageUnit + pageGap}
}()

// A styled character is one with its looks.
type styled struct {
	r           rune
	color       uint32
	set         bool
	bold, slant bool
	scramble    bool
	// pages tells that its text is written with the pages.
	pages bool
}

func (a *assets) advance(s styled) float64 {
	g := a.sign(s.r, s.pages)
	if s.bold && g.advance > 0 {
		// Bold letters are drawn twice, a pixel of theirs apart.
		if g.unit == 0 {
			return g.advance + a.boldGap(s)
		}
		return g.advance + g.unit
	}
	return g.advance
}

func (a *assets) boldGap(s styled) float64 {
	if s.pages {
		return pageUnit
	}
	return 1
}

// lineWidth is how far the pen moves over a line, with the gap behind it.
func (a *assets) lineWidth(line []styled) float64 {
	w := 0.
	for _, s := range line {
		w += a.advance(s)
	}
	return w
}

// markPages writes a whole text with the pages if one of its characters needs them.
func markPages(lines ...[]styled) {
	if !slices.ContainsFunc(lines, func(line []styled) bool {
		return slices.ContainsFunc(line, func(s styled) bool { return needsPages(s.r) })
	}) {
		return
	}
	for _, line := range lines {
		for i := range line {
			line[i].pages = true
		}
	}
}

// wrap breaks lines at spaces so that none is wider than width. A word that is
// too long by itself is broken too, with a hyphen if it should have one.
func (a *assets) wrap(lines [][]styled, width float64, hyphen bool) [][]styled {
	var out [][]styled
	for _, line := range lines {
		start, space, pen := 0, -1, 0.
		for i := 0; i < len(line) && len(out) < maxTextLines; i++ {
			s := line[i]
			step := a.advance(s)
			if s.r == ' ' {
				space = i
			} else if pen+step > width+1e-6 && i > start {
				if space >= start {
					out = append(out, line[start:space])
					start = space + 1
				} else {
					at, dash := i, s
					dash.r = '-'
					if hyphen {
						for at > start+1 && a.lineWidth(line[start:at])+a.advance(dash) > width {
							at--
						}
						out = append(out, append(slices.Clone(line[start:at]), dash))
					} else {
						out = append(out, line[start:at])
					}
					start = at
				}
				space, pen = -1, a.lineWidth(line[start:i])
			}
			pen += step
		}
		out = append(out, line[min(start, len(line)):])
	}
	return out
}

// write draws a line with its letters' top left at a place, as far as it is in
// clip. k is how many pixels of the picture one of the interface has, and ink
// sets one.
func (a *assets) write(line []styled, x, y, k float64, color uint32, tick uint64, shadow bool, clip image.Rectangle, ink func(x, y int, c [3]uint8, alpha float64)) {
	pen := x
	for i, s := range line {
		if pen > float64(clip.Max.X)+overhang*k {
			break
		}
		step := a.advance(s) * k
		if pen+step < float64(clip.Min.X)-overhang*k {
			pen += step
			continue
		}
		g := a.sign(s.r, s.pages)
		if s.scramble && g.tex != nil && !privateRune(s.r) {
			g = a.scrambled(s, g, uint64(i)*31+tick/2*17+uint64(s.r))
		}
		paint := color
		if s.set {
			paint = s.color
		}
		if g.tex != nil {
			if shadow {
				// Shadows are as far away as a pixel of the letter.
				a.writeSign(g, s, pen+g.unit*k, y+g.unit*k, k, paint>>2&0x3f3f3f, clip, ink)
			}
			a.writeSign(g, s, pen, y, k, paint, clip, ink)
		}
		pen += step
	}
}

// overhang is how far a letter can reach out of its place, by leaning, its
// shadow or as an icon.
const overhang = 4

// scrambled is another letter that is as wide.
func (a *assets) scrambled(s styled, like sign, seed uint64) sign {
	for i := range uint64(8) {
		if g := a.sign(rune('!'+(seed+i*13)%94), s.pages); g.advance == like.advance {
			return g
		}
	}
	return like
}

func (a *assets) writeSign(g sign, s styled, x, y, k float64, color uint32, clip image.Rectangle, ink func(x, y int, c [3]uint8, alpha float64)) {
	unit := g.unit * k
	x, y = x+g.x*k, y+g.y*k
	w, h := g.ink.Dx(), g.ink.Dy()
	tint := rgb8(color)
	again := 1
	if s.bold {
		again = 2
	}
	for py := max(clip.Min.Y, pixelAt(y)); py < min(clip.Max.Y, pixelAt(y+float64(h)*unit)); py++ {
		ty := min(h-1, max(0, int((float64(py)+.5-y)/unit)))
		lean := 0.
		if s.slant {
			lean = k * (1 - 2*(float64(py)+.5-y)/(float64(h)*unit))
		}
		row := g.tex.Pix[g.tex.PixOffset(g.ink.Min.X, g.ink.Min.Y+ty):]
		for twice := range again {
			from := x + lean + float64(twice)*unit
			for px := max(clip.Min.X, pixelAt(from)); px < min(clip.Max.X, pixelAt(from+float64(w)*unit)); px++ {
				t := row[4*min(w-1, max(0, int((float64(px)+.5-from)/unit))):]
				if t[3] > 0 {
					ink(px, py, [3]uint8{uint8(int(t[0]) * int(tint[0]) / 255), uint8(int(t[1]) * int(tint[1]) / 255), uint8(int(t[2]) * int(tint[2]) / 255)}, float64(t[3])/255)
				}
			}
		}
	}
}

// pixelAt is the first pixel whose middle lies behind a place.
func pixelAt(v float64) int { return floor(float32(v + .5)) }
