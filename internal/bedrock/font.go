package bedrock

import (
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A bitmap font of this project's own: five by seven pixels for each printable
// character from the space on, a row in two digits, the left pixel highest.
const fontRows = "" +
	"00000000000000" + "04040404040004" + "0a0a0a00000000" + "0a0a1f0a1f0a0a" + "040f140e051e04" + "18190204081303" + "0c12140815120d" + "10100000000000" +
	"02040808080402" + "08040202020408" + "00140814000000" + "0004041f040400" + "00000000001010" + "0000001f000000" + "00000000000010" + "00010204081000" +
	"0e11131519110e" + "040c040404041f" + "0e11010204081f" + "1f02040201110e" + "02060a121f0202" + "1f101e0101110e" + "0608101e11110e" + "1f010204080808" +
	"0e11110e11110e" + "0e11110f01020c" + "00001000000010" + "00001000001010" + "02040810080402" + "00001f001f0000" + "08040201020408" + "0e110102040004" +
	"0e11010d15150e" + "0e1111111f1111" + "1e11111e11111e" + "0e11101010110e" + "1c12111111121c" + "1f10101e10101f" + "1f10101e101010" + "0e11101711110f" +
	"1111111f111111" + "0e04040404040e" + "0702020202120c" + "11121418141211" + "1010101010101f" + "111b1515111111" + "11111915131111" + "0e11111111110e" +
	"1e11111e101010" + "0e11111115120d" + "1e11111e141211" + "0f10100e01011e" + "1f040404040404" + "1111111111110e" + "11111111110a04" + "1111111515150a" +
	"11110a040a1111" + "1111110a040404" + "1f01020408101f" + "0e08080808080e" + "00100804020100" + "0e02020202020e" + "040a1100000000" + "0000000000001f" +
	"10080000000000" + "00000e010f110f" + "1010161911111e" + "00000e1010110e" + "01010d1311110f" + "00000e111f100e" + "06081e08080808" + "000f11110f010e" +
	"10101619111111" + "10001010101010" + "0100010101110e" + "10101214181412" + "10101010101008" + "00001a15151111" + "00001619111111" + "00000e1111110e" +
	"00001e111e1010" + "00000d130f0101" + "00001619101010" + "00000e100e011e" + "08081c08080804" + "0000111111130d" + "00001111110a04" + "0000111115150a" +
	"0000110a040a11" + "000011110f010e" + "00001f0204081f" + "02040408040402" + "04040404040404" + "08040402040408" + "00000815020000"

// Letters with marks are drawn without them, and some signs as their nearest one.
var plainRunes = func() map[rune]rune {
	out := map[rune]rune{}
	for _, set := range []string{"AÀÁÂÃÄÅĀĂĄ", "CÇĆĈĊČ", "DÐĎĐ", "EÈÉÊËĒĔĖĘĚ", "GĜĞĠĢ", "HĤĦ", "IÌÍÎÏĨĪĬĮİ", "JĴ", "KĶ", "LĹĻĽĿŁ", "NÑŃŅŇ", "OÒÓÔÕÖØŌŎŐ",
		"RŔŖŘ", "SŚŜŞŠ", "TŢŤŦ", "UÙÚÛÜŨŪŬŮŰŲ", "WŴ", "YÝŶŸ", "ZŹŻŽ", "aàáâãäåāăą", "cçćĉċč", "dðďđ", "eèéêëēĕėęě", "gĝğġģ", "hĥħ", "iìíîïĩīĭįı", "jĵ",
		"kķ", "lĺļľŀł", "nñńņň", "oòóôõöøōŏő", "rŕŗř", "sśŝşšß", "tţťŧ", "uùúûüũūŭůűų", "wŵ", "yýÿŷ", "zźżž", "-–—−¬", "'‘’", "\"“”„«»", ".·•…∙", "x×", "0∅", "2²", "?¿", "!¡", "AªΔ", "Bβ", "EΣ∈Œ", "OΦΘΩº", "aα", "cȇ©", "dδ", "nπⁿ∩", "oσœ", "uμ", "tτ",
		"8∞", "=≡", ">≥", "<≤", "|⌠⌡", "~≈", "v√", "%½¼", "R®", "T™", "S§", "L£", "fƒ", "+÷", "GΓ"} {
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

// Letters that reach below the line, two rows of them as far as the eighth.
var lowRows = map[rune][8]uint8{
	'g': {0, 0, 0x0e, 0x11, 0x11, 0x0f, 0x01, 0x1e}, 'j': {1, 0, 1, 1, 1, 1, 0x11, 0x0e}, 'p': {0, 0, 0x1e, 0x11, 0x11, 0x1e, 0x10, 0x10},
	'q': {0, 0, 0x0f, 0x11, 0x11, 0x0f, 0x01, 0x01}, 'y': {0, 0, 0x11, 0x11, 0x11, 0x0f, 0x01, 0x1e}, ',': {0, 0, 0, 0, 0, 0, 0x10, 0x10}, ';': {0, 0, 0x10, 0, 0, 0, 0x10, 0x10},
}

// builtinRows are the eight rows of every letter.
var builtinRows = func() [95][8]uint8 {
	var out [95][8]uint8
	for i := range out {
		for row := range 7 {
			fmt.Sscanf(fontRows[i*14+row*2:i*14+row*2+2], "%02x", &out[i][row])
		}
		if low, ok := lowRows[rune(' '+i)]; ok {
			out[i] = low
		}
	}
	return out
}()

// The colours of formatting codes, as the client has them since 26.50.
var textColors = map[rune]uint32{'0': 0x000000, '1': 0x0000aa, '2': 0x00aa00, '3': 0x00aaaa, '4': 0xaa0000, '5': 0xaa00aa, '6': 0xffaa00, '7': 0xaaaaaa,
	'8': 0x555555, '9': 0x447fff, 'a': 0x55ff55, 'b': 0x55ffff, 'c': 0xff5555, 'd': 0xff55ff, 'e': 0xffff55, 'f': 0xffffff, 'g': 0xefce16,
	'h': 0xd9ccb8, 'i': 0xa9b4b7, 'j': 0x8f727d, 'm': 0xee222c, 'n': 0xc87363, 'p': 0xffbf1e, 'q': 0x13a045, 's': 0x5fecff, 't': 0x577bff, 'u': 0xb66cdd,
	'v': 0xff6a00, 'w': 0x8bb3ff}

const (
	maxTextRunes = 8192
	maxTextLines = 256
)

// styledLines splits a text into lines of characters with their looks. Each line
// is written with the pages if it needs them.
func styledLines(text string) [][]styled {
	lines := splitLines(text)
	for _, line := range lines {
		markPages(line)
	}
	return lines
}

func splitLines(text string) [][]styled {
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
				// A colour leaves the other codes as they are.
				if color, ok := textColors[c]; ok {
					style.color, style.set = color, true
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
		w = max(w, c.lineWidth(line))
	}
	return w
}

// lineWidth is how wide a line looks, without the gap behind it.
func (c *canvas) lineWidth(line []styled) int {
	return max(0, int(math.Ceil(c.a.lineWidth(line)))-1)
}

// line draws one line with its top left at a place, size times as large.
func (c *canvas) line(line []styled, x, y, size int, color uint32, alpha float64, shadow bool) {
	if c.idle {
		return
	}
	c.a.write(line, float64(x*c.scale), float64(y*c.scale), float64(c.scale*size), color, c.tick, shadow, func(px, py int, ink [3]uint8, share float64) {
		c.pixel(px, py, ink, alpha*share)
	})
}

// text draws lines from the top left. align moves each to the middle (.5) or
// the right (1) of the place.
func (c *canvas) text(text string, x, y, size int, color uint32, alpha, align float64, shadow bool) int {
	lines := styledLines(text)
	for i, line := range lines {
		c.line(line, x-int(float64(c.lineWidth(line)*size)*align), y+i*lineHeight*size, size, color, alpha, shadow)
	}
	return len(lines) * lineHeight * size
}

// paragraph wraps a text to a width and draws at most so many lines of it.
func (c *canvas) paragraph(text string, x, y, width, lines int, color uint32, alpha float64) int {
	all := c.a.wrap(styledLines(text), float64(width+1), false)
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

// A textPicture is a text drawn on a clear picture, for texts that stand in the
// world. w and h are its size in pixels of the interface. The picture has k for
// each of them and begins at x and y, as icons may be larger than their line.
type textPicture struct {
	im            *image.NRGBA
	w, h, x, y, k float64
}

// textImage draws a text with every line in the middle.
func (a *assets) textImage(text string, color uint32, gap int, tick uint64) textPicture {
	key := textKey{text: clip(text, 4096), color: color, gap: gap}
	if strings.Contains(text, "\u00a7k") {
		key.tick = tick / 2
	}
	if a != nil {
		if out, ok := a.texts[key]; ok {
			return out
		}
	}
	lines := styledLines(key.text)
	lines = lines[:min(len(lines), 64)]
	out := textPicture{w: 1, h: float64(len(lines)*(glyphHeight+gap) - gap), k: 1}
	above, below := 0., 0.
	for i, line := range lines {
		out.w = max(out.w, min(2048, a.lineWidth(line)))
		top := float64(i * (glyphHeight + gap))
		for _, s := range line {
			g := a.sign(s.r, s.pages)
			if g.unit == pageUnit {
				out.k = 1 / pageUnit
			}
			above, below = max(above, -g.y-top), max(below, top+g.y+float64(g.ink.Dy())*g.unit-out.h)
		}
	}
	out.x, out.y = -1, -math.Ceil(above)-1
	im := image.NewNRGBA(image.Rect(0, 0, int(math.Ceil(out.w+2)*out.k), int((out.h-out.y+math.Ceil(below)+1)*out.k)))
	for i, line := range lines {
		x, y := (out.w-a.lineWidth(line))/2-out.x, float64(i*(glyphHeight+gap))-out.y
		a.write(line, x*out.k, y*out.k, out.k, color, tick, false, func(px, py int, ink [3]uint8, share float64) {
			if !image.Pt(px, py).In(im.Rect) {
				return
			}
			p := im.Pix[im.PixOffset(px, py):]
			// Ink on ink, for letters that overlap.
			under := float64(p[3]) / 255 * (1 - share)
			for k := range 3 {
				p[k] = uint8((float64(ink[k])*share + float64(p[k])*under) / (share + under))
			}
			p[3] = uint8(255*(share+under) + .5)
		})
	}
	out.im = im
	if a != nil {
		if len(a.texts) > 512 {
			clear(a.texts)
		}
		a.texts[key] = out
	}
	return out
}
