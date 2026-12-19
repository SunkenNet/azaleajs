package render

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"math"
)

// Ubuntu-Light is egui's default proportional font (epaint_default_fonts, Ubuntu Font Licence in fonts/UFL.txt).
//
//go:embed fonts/Ubuntu-Light.ttf
var ubuntuLight []byte

// ttfFont is the part of a TrueType file the HUD needs: metrics, the character map and glyf outlines.
type ttfFont struct {
	unitsPerEm               float32
	ascent, descent, lineGap float32
	numGlyphs, numHMetrics   int
	cmap, hmtx, loca, glyf   []byte
	longLoca                 bool
}

var errBadFont = errors.New("unsupported TrueType font")

func parseTTF(data []byte) (*ttfFont, error) {
	if len(data) < 12 {
		return nil, errBadFont
	}
	tables := map[string][]byte{}
	count := int(binary.BigEndian.Uint16(data[4:]))
	for i := range count {
		rec := 12 + 16*i
		if rec+16 > len(data) {
			return nil, errBadFont
		}
		off, length := binary.BigEndian.Uint32(data[rec+8:]), binary.BigEndian.Uint32(data[rec+12:])
		if uint64(off)+uint64(length) > uint64(len(data)) {
			return nil, errBadFont
		}
		tables[string(data[rec:rec+4])] = data[off : off+length]
	}
	head, hhea, maxp, os2 := tables["head"], tables["hhea"], tables["maxp"], tables["OS/2"]
	f := &ttfFont{hmtx: tables["hmtx"], loca: tables["loca"], glyf: tables["glyf"]}
	if len(head) < 54 || len(hhea) < 36 || len(maxp) < 6 || f.hmtx == nil || f.loca == nil || f.glyf == nil {
		return nil, errBadFont
	}
	i16 := func(b []byte, at int) float32 { return float32(int16(binary.BigEndian.Uint16(b[at:]))) }
	f.unitsPerEm = float32(binary.BigEndian.Uint16(head[18:]))
	f.longLoca = binary.BigEndian.Uint16(head[50:]) == 1
	f.numGlyphs = int(binary.BigEndian.Uint16(maxp[4:]))
	f.numHMetrics = int(binary.BigEndian.Uint16(hhea[34:]))
	// ttf-parser's ascender/descender/line_gap: OS/2 typographic metrics when USE_TYPO_METRICS is set, else hhea.
	if len(os2) >= 74 && binary.BigEndian.Uint16(os2[62:])&0x80 != 0 {
		f.ascent, f.descent, f.lineGap = i16(os2, 68), i16(os2, 70), i16(os2, 72)
	} else {
		f.ascent, f.descent, f.lineGap = i16(hhea, 4), i16(hhea, 6), i16(hhea, 8)
	}
	f.cmap = findCmap4(tables["cmap"])
	if f.cmap == nil || f.numHMetrics == 0 || f.unitsPerEm == 0 || f.ascent == f.descent {
		return nil, errBadFont
	}
	return f, nil
}

func findCmap4(cmap []byte) []byte {
	if len(cmap) < 4 {
		return nil
	}
	for i := range int(binary.BigEndian.Uint16(cmap[2:])) {
		rec := 4 + 8*i
		if rec+8 > len(cmap) {
			return nil
		}
		platform, encoding := binary.BigEndian.Uint16(cmap[rec:]), binary.BigEndian.Uint16(cmap[rec+2:])
		off := int(binary.BigEndian.Uint32(cmap[rec+4:]))
		unicodeTable := platform == 0 || (platform == 3 && encoding == 1)
		if unicodeTable && off+4 <= len(cmap) && binary.BigEndian.Uint16(cmap[off:]) == 4 {
			return cmap[off:]
		}
	}
	return nil
}

func (f *ttfFont) heightUnscaled() float32 { return f.ascent - f.descent }

func (f *ttfFont) glyphIndex(r rune) uint16 {
	if r < 0 || r > 0xFFFF {
		return 0
	}
	c := uint16(r)
	t := f.cmap
	segX2 := int(binary.BigEndian.Uint16(t[6:]))
	ends, starts := 14, 16+segX2
	deltas, ranges := starts+segX2, starts+2*segX2
	if ranges+segX2 > len(t) {
		return 0
	}
	for s := 0; s < segX2; s += 2 {
		if binary.BigEndian.Uint16(t[ends+s:]) < c {
			continue
		}
		start := binary.BigEndian.Uint16(t[starts+s:])
		if c < start {
			return 0
		}
		delta := binary.BigEndian.Uint16(t[deltas+s:])
		rangeOff := int(binary.BigEndian.Uint16(t[ranges+s:]))
		if rangeOff == 0 {
			return c + delta
		}
		at := ranges + s + rangeOff + 2*int(c-start)
		if at+2 > len(t) {
			return 0
		}
		if g := binary.BigEndian.Uint16(t[at:]); g != 0 {
			return g + delta
		}
		return 0
	}
	return 0
}

func (f *ttfFont) advanceUnscaled(g uint16) float32 {
	i := min(int(g), f.numHMetrics-1)
	if 4*i+2 > len(f.hmtx) {
		return 0
	}
	return float32(binary.BigEndian.Uint16(f.hmtx[4*i:]))
}

func (f *ttfFont) glyphData(g uint16) []byte {
	if int(g) >= f.numGlyphs {
		return nil
	}
	var start, end int
	if f.longLoca {
		if 4*int(g)+8 > len(f.loca) {
			return nil
		}
		start, end = int(binary.BigEndian.Uint32(f.loca[4*g:])), int(binary.BigEndian.Uint32(f.loca[4*g+4:]))
	} else {
		if 2*int(g)+4 > len(f.loca) {
			return nil
		}
		start, end = 2*int(binary.BigEndian.Uint16(f.loca[2*g:])), 2*int(binary.BigEndian.Uint16(f.loca[2*g+2:]))
	}
	if start >= end || end > len(f.glyf) {
		return nil
	}
	return f.glyf[start:end]
}

type pt struct{ X, Y float32 }

func (a pt) add(b pt) pt             { return pt{a.X + b.X, a.Y + b.Y} }
func (a pt) sub(b pt) pt             { return pt{a.X - b.X, a.Y - b.Y} }
func (a pt) mul(s float32) pt        { return pt{a.X * s, a.Y * s} }
func (a pt) div(s float32) pt        { return pt{a.X / s, a.Y / s} }
func (a pt) neg() pt                 { return pt{-a.X, -a.Y} }
func (a pt) rot90() pt               { return pt{a.Y, -a.X} }
func (a pt) lengthSq() float32       { return a.X*a.X + a.Y*a.Y }
func (a pt) lerp(b pt, t float32) pt { return pt{a.X + t*(b.X-a.X), a.Y + t*(b.Y-a.Y)} }

func (a pt) normalized() pt {
	length := float32(math.Hypot(float64(a.X), float64(a.Y)))
	if length <= 0 {
		return a
	}
	return a.div(length)
}

// outlineCurve is a line (ctrl unused) or a quadratic curve, in font units with y up.
type outlineCurve struct {
	quad           bool
	from, ctrl, to pt
}

type glyphOutline struct {
	curves   []outlineCurve
	min, max pt
}

// outlineBuilder turns TrueType contour points into curves the way ttf-parser and ab_glyph do, so the rasterized
// coverage matches egui's.
type outlineBuilder struct {
	out                                 *glyphOutline
	transform                           [6]float32
	last, move                          pt
	hasMove                             bool
	firstOn, firstOff, lastOff          pt
	hasFirstOn, hasFirstOff, hasLastOff bool
}

func (b *outlineBuilder) apply(p pt) pt {
	t := b.transform
	p = pt{t[0]*p.X + t[2]*p.Y + t[4], t[1]*p.X + t[3]*p.Y + t[5]}
	b.out.min = pt{min(b.out.min.X, p.X), min(b.out.min.Y, p.Y)}
	b.out.max = pt{max(b.out.max.X, p.X), max(b.out.max.Y, p.Y)}
	return p
}

func (b *outlineBuilder) moveTo(p pt) {
	p = b.apply(p)
	b.last, b.move, b.hasMove = p, p, true
}

func (b *outlineBuilder) lineTo(p pt) {
	p = b.apply(p)
	b.out.curves = append(b.out.curves, outlineCurve{from: b.last, to: p})
	b.last = p
}

func (b *outlineBuilder) quadTo(c, p pt) {
	c, p = b.apply(c), b.apply(p)
	b.out.curves = append(b.out.curves, outlineCurve{quad: true, from: b.last, ctrl: c, to: p})
	b.last = p
}

func (b *outlineBuilder) close() {
	if b.hasMove {
		b.out.curves = append(b.out.curves, outlineCurve{from: b.last, to: b.move})
		b.hasMove = false
	}
}

func (b *outlineBuilder) push(p pt, onCurve, lastPoint bool) {
	switch {
	case !b.hasFirstOn && onCurve:
		b.firstOn, b.hasFirstOn = p, true
		b.moveTo(p)
	case !b.hasFirstOn && b.hasFirstOff:
		mid := b.firstOff.lerp(p, 0.5)
		b.firstOn, b.hasFirstOn = mid, true
		b.lastOff, b.hasLastOff = p, true
		b.moveTo(mid)
	case !b.hasFirstOn:
		b.firstOff, b.hasFirstOff = p, true
	case b.hasLastOff && onCurve:
		b.hasLastOff = false
		b.quadTo(b.lastOff, p)
	case b.hasLastOff:
		mid := b.lastOff.lerp(p, 0.5)
		b.quadTo(b.lastOff, mid)
		b.lastOff = p
	case onCurve:
		b.lineTo(p)
	default:
		b.lastOff, b.hasLastOff = p, true
	}
	if lastPoint {
		b.finishContour()
	}
}

func (b *outlineBuilder) finishContour() {
	if b.hasFirstOff && b.hasLastOff {
		b.hasLastOff = false
		b.quadTo(b.lastOff, b.lastOff.lerp(b.firstOff, 0.5))
	}
	switch {
	case b.hasFirstOn && b.hasFirstOff:
		b.quadTo(b.firstOff, b.firstOn)
	case b.hasFirstOn && b.hasLastOff:
		b.quadTo(b.lastOff, b.firstOn)
	case b.hasFirstOn:
		b.lineTo(b.firstOn)
	}
	b.hasFirstOn, b.hasFirstOff, b.hasLastOff = false, false, false
	b.close()
}

// outline returns the glyph's curves and bounds; false for glyphs without an outline (spaces).
func (f *ttfFont) outline(g uint16) (glyphOutline, bool) {
	out := glyphOutline{min: pt{math.MaxFloat32, math.MaxFloat32}, max: pt{-math.MaxFloat32, -math.MaxFloat32}}
	b := &outlineBuilder{out: &out}
	if !f.addGlyph(b, g, [6]float32{1, 0, 0, 1, 0, 0}, 0) || len(out.curves) == 0 {
		return glyphOutline{}, false
	}
	// ab_glyph takes the bounds through ttf-parser's integer Rect.
	out.min = pt{float32(math.Floor(float64(out.min.X))), float32(math.Floor(float64(out.min.Y)))}
	out.max = pt{float32(math.Ceil(float64(out.max.X))), float32(math.Ceil(float64(out.max.Y)))}
	return out, out.min.X < out.max.X && out.min.Y < out.max.Y
}

func (f *ttfFont) addGlyph(b *outlineBuilder, g uint16, transform [6]float32, depth int) bool {
	data := f.glyphData(g)
	if len(data) < 10 || depth > 8 {
		return false
	}
	contours := int(int16(binary.BigEndian.Uint16(data)))
	if contours < 0 {
		return f.addComposite(b, data[10:], transform, depth)
	}
	b.transform = transform
	return addSimpleGlyph(b, data[10:], contours)
}

func addSimpleGlyph(b *outlineBuilder, data []byte, contours int) bool {
	if len(data) < 2*contours+2 {
		return false
	}
	ends := make([]int, contours)
	points := 0
	for i := range contours {
		ends[i] = int(binary.BigEndian.Uint16(data[2*i:]))
		points = ends[i] + 1
	}
	at := 2*contours + 2 + int(binary.BigEndian.Uint16(data[2*contours:]))
	flags := make([]byte, 0, points)
	for len(flags) < points {
		if at >= len(data) {
			return false
		}
		flag := data[at]
		at++
		flags = append(flags, flag)
		if flag&8 != 0 {
			if at >= len(data) {
				return false
			}
			for range data[at] {
				flags = append(flags, flag)
			}
			at++
		}
	}
	flags = flags[:points]
	coords := func(short, same byte) ([]float32, bool) {
		values := make([]float32, points)
		v := 0
		for i, flag := range flags {
			switch {
			case flag&short != 0:
				if at >= len(data) {
					return nil, false
				}
				if flag&same != 0 {
					v += int(data[at])
				} else {
					v -= int(data[at])
				}
				at++
			case flag&same == 0:
				if at+2 > len(data) {
					return nil, false
				}
				v += int(int16(binary.BigEndian.Uint16(data[at:])))
				at += 2
			}
			values[i] = float32(v)
		}
		return values, true
	}
	xs, ok := coords(2, 16)
	if !ok {
		return false
	}
	ys, ok := coords(4, 32)
	if !ok {
		return false
	}
	contour := 0
	for i := range points {
		last := contour < contours && i == ends[contour]
		b.push(pt{xs[i], ys[i]}, flags[i]&1 != 0, last)
		if last {
			contour++
		}
	}
	return true
}

func (f *ttfFont) addComposite(b *outlineBuilder, data []byte, parent [6]float32, depth int) bool {
	for at := 0; at+4 <= len(data); {
		flags := binary.BigEndian.Uint16(data[at:])
		g := binary.BigEndian.Uint16(data[at+2:])
		at += 4
		var dx, dy float32
		if flags&1 != 0 {
			if at+4 > len(data) {
				return false
			}
			dx, dy = float32(int16(binary.BigEndian.Uint16(data[at:]))), float32(int16(binary.BigEndian.Uint16(data[at+2:])))
			at += 4
		} else {
			if at+2 > len(data) {
				return false
			}
			dx, dy = float32(int8(data[at])), float32(int8(data[at+1]))
			at += 2
		}
		if flags&2 == 0 {
			dx, dy = 0, 0
		}
		f2dot14 := func() float32 {
			v := float32(int16(binary.BigEndian.Uint16(data[at:]))) / 16384
			at += 2
			return v
		}
		local := [6]float32{1, 0, 0, 1, dx, dy}
		switch {
		case flags&8 != 0 && at+2 <= len(data):
			s := f2dot14()
			local[0], local[3] = s, s
		case flags&0x40 != 0 && at+4 <= len(data):
			local[0] = f2dot14()
			local[3] = f2dot14()
		case flags&0x80 != 0 && at+8 <= len(data):
			local[0], local[1], local[2], local[3] = f2dot14(), f2dot14(), f2dot14(), f2dot14()
		}
		combined := [6]float32{
			parent[0]*local[0] + parent[2]*local[1], parent[1]*local[0] + parent[3]*local[1],
			parent[0]*local[2] + parent[2]*local[3], parent[1]*local[2] + parent[3]*local[3],
			parent[0]*local[4] + parent[2]*local[5] + parent[4], parent[1]*local[4] + parent[3]*local[5] + parent[5],
		}
		f.addGlyph(b, g, combined, depth+1)
		if flags&0x20 == 0 {
			break
		}
	}
	return true
}

// rasterizer is ab_glyph_rasterizer: signed area accumulation, summed along each row.
type rasterizer struct {
	width, height int
	a             []float32
}

func newRasterizer(width, height int) *rasterizer {
	return &rasterizer{width: width, height: height, a: make([]float32, width*height+4)}
}

func (r *rasterizer) drawLine(p0, p1 pt) {
	const f32Epsilon = 1.1920929e-07
	if float32(math.Abs(float64(p0.Y-p1.Y))) <= f32Epsilon {
		return
	}
	dir := float32(1)
	if p0.Y >= p1.Y {
		dir, p0, p1 = -1, p1, p0
	}
	dxdy := (p1.X - p0.X) / (p1.Y - p0.Y)
	x := p0.X
	y0 := 0
	if p0.Y > 0 {
		y0 = int(p0.Y)
	}
	if p0.Y < 0 {
		x -= p0.Y * dxdy
	}
	end := min(r.height, int(math.Ceil(float64(p1.Y))))
	// A write outside the buffer skips the rest of the row, x included, as the Rust macro's `continue` does.
	add := func(i int, v float32) bool {
		if i < 0 || i >= len(r.a) {
			return false
		}
		r.a[i] += v
		return true
	}
	for y := y0; y < end; y++ {
		linestart := y * r.width
		dy := min(float32(y+1), p1.Y) - max(float32(y), p0.Y)
		xnext := x + dxdy*dy
		d := dy * dir
		x0, x1 := x, xnext
		if x >= xnext {
			x0, x1 = xnext, x
		}
		x0floor := float32(math.Floor(float64(x0)))
		x0i := int(x0floor)
		x1ceil := float32(math.Ceil(float64(x1)))
		x1i := int(x1ceil)
		start := linestart + x0i
		if start < 0 {
			continue
		}
		if x1i <= x0i+1 {
			xmf := 0.5*(x+xnext) - x0floor
			if !add(start, d-d*xmf) || !add(start+1, d*xmf) {
				continue
			}
		} else {
			s := 1 / (x1 - x0)
			x0f := x0 - x0floor
			a0 := 0.5 * s * (1 - x0f) * (1 - x0f)
			x1f := x1 - x1ceil + 1
			am := 0.5 * s * x1f * x1f
			if !add(start, d*a0) {
				continue
			}
			if x1i == x0i+2 {
				if !add(start+1, d*(1-a0-am)) {
					continue
				}
			} else {
				a1 := s * (1.5 - x0f)
				if !add(start+1, d*(a1-a0)) {
					continue
				}
				skipped := false
				for xi := x0i + 2; xi < x1i-1; xi++ {
					if !add(linestart+xi, d*s) {
						skipped = true
						break
					}
				}
				if skipped {
					continue
				}
				a2 := a1 + float32(x1i-x0i-3)*s
				if !add(linestart+x1i-1, d*(1-a2-am)) {
					continue
				}
			}
			if !add(linestart+x1i, d*am) {
				continue
			}
		}
		x = xnext
	}
}

func (r *rasterizer) drawQuad(p0, p1, p2 pt) {
	devx := p0.X - 2*p1.X + p2.X
	devy := p0.Y - 2*p1.Y + p2.Y
	devsq := devx*devx + devy*devy
	if devsq < 0.333 {
		r.drawLine(p0, p2)
		return
	}
	const tol = 3
	root := float32(math.Sqrt(float64(tol * devsq)))
	n := 1 + int(math.Floor(float64(float32(math.Sqrt(float64(root))))))
	p := p0
	nrecip := 1 / float32(n)
	t := float32(0)
	for range n - 1 {
		t += nrecip
		pn := p0.lerp(p1, t).lerp(p1.lerp(p2, t), t)
		r.drawLine(p, pn)
		p = pn
	}
	r.drawLine(p, p2)
}

// coverage is the accumulated area per pixel, row-major.
func (r *rasterizer) coverage() []float32 {
	out := make([]float32, r.width*r.height)
	acc := float32(0)
	for i := range out {
		acc += r.a[i]
		out[i] = float32(math.Abs(float64(acc)))
	}
	return out
}

// alphaFromCoverage is epaint's dark-mode TwoCoverageMinusCoverageSq, rounded like linear_u8_from_linear_f32.
func alphaFromCoverage(c float32) uint8 {
	c = min(max(c, 0), 1)
	a := 2*c - c*c
	return uint8(a*255 + 0.5)
}

// fontFace is one egui FontImpl: Ubuntu-Light at one text size, with metrics rounded the way epaint rounds them.
type fontFace struct {
	rowHeight, ascent float32
	glyphs            map[rune]faceGlyph
	replacement       faceGlyph
}

// faceGlyph is a glyph's advance and its bitmap in the atlas; w == 0 for glyphs that draw nothing.
type faceGlyph struct {
	advance      float32
	offset       pt
	w, h, ax, ay int
}

func roundUI(v float32) float32 { return float32(math.Round(float64(v*32))) / 32 }

func roundPx(v float32) float32 { return float32(math.Round(float64(v))) }

// textSizes are egui's default Body (also Button) and Heading sizes in points.
const (
	bodySize    = 12.5
	headingSize = 18
	tabSize     = 4
)

// uiAtlas packs glyph bitmaps in rows with one pixel of padding, like epaint's TextureAtlas; the top-left pixel is
// opaque white for untextured shapes.
type uiAtlas struct {
	width, height               int
	pixels                      []byte
	cursorX, cursorY, rowHeight int
}

func (a *uiAtlas) allocate(w, h int) (int, int) {
	if a.cursorX+w > a.width {
		a.cursorX, a.cursorY, a.rowHeight = 0, a.cursorY+a.rowHeight+1, 0
	}
	a.rowHeight = max(a.rowHeight, h)
	for a.cursorY+a.rowHeight > a.height {
		a.height *= 2
		a.pixels = append(a.pixels, make([]byte, len(a.pixels))...)
	}
	x, y := a.cursorX, a.cursorY
	a.cursorX += w + 1
	return x, y
}

// atlasRunes are rasterized up front, as the texture is uploaded once; other characters draw as the replacement
// glyph.
var atlasRunes = [][2]rune{{0x20, 0x7e}, {0xa0, 0x17f}, {0x2010, 0x203a}, {0x2190, 0x2193}, {0x25fb, 0x25fb}}

func newFontFace(f *ttfFont, atlas *uiAtlas, size float32) *fontFace {
	height := f.heightUnscaled()
	scale := size * (height / f.unitsPerEm)
	metric := func(unscaled float32) float32 { return roundUI(scale / height * unscaled) }
	ascent, descent, lineGap := metric(f.ascent), metric(f.descent), metric(f.lineGap)
	face := &fontFace{rowHeight: ascent - descent + lineGap, ascent: ascent, glyphs: map[rune]faceGlyph{}}
	// epaint rasterizes and advances at the whole-pixel size (egui issue 382).
	px := roundPx(scale) / height
	for _, span := range atlasRunes {
		for c := span[0]; c <= span[1]; c++ {
			if g := f.glyphIndex(c); g != 0 {
				face.glyphs[c] = rasterizeGlyph(f, atlas, g, px)
			}
		}
	}
	if g, ok := face.glyphs['◻']; ok {
		face.replacement = g
	} else {
		face.replacement = face.glyphs['?']
	}
	return face
}

func rasterizeGlyph(f *ttfFont, atlas *uiAtlas, g uint16, px float32) faceGlyph {
	glyph := faceGlyph{advance: px * f.advanceUnscaled(g)}
	outline, ok := f.outline(g)
	if !ok {
		return glyph
	}
	floor := func(v float32) float32 { return float32(math.Floor(float64(v))) }
	ceil := func(v float32) float32 { return float32(math.Ceil(float64(v))) }
	minPx := pt{floor(outline.min.X * px), floor(outline.max.Y * -px)}
	maxPx := pt{ceil(outline.max.X * px), ceil(outline.min.Y * -px)}
	w, h := int(maxPx.X-minPx.X), int(maxPx.Y-minPx.Y)
	if w <= 0 || h <= 0 {
		return glyph
	}
	r := newRasterizer(w, h)
	offset := minPx.neg()
	scaleUp := func(p pt) pt { return pt{p.X * px, p.Y * -px}.add(offset) }
	for _, c := range outline.curves {
		if c.quad {
			r.drawQuad(scaleUp(c.from), scaleUp(c.ctrl), scaleUp(c.to))
		} else {
			r.drawLine(scaleUp(c.from), scaleUp(c.to))
		}
	}
	ax, ay := atlas.allocate(w, h)
	for i, v := range r.coverage() {
		if v > 0 {
			a := alphaFromCoverage(v)
			at := ((ay+i/w)*atlas.width + ax + i%w) * 4
			atlas.pixels[at], atlas.pixels[at+1], atlas.pixels[at+2], atlas.pixels[at+3] = a, a, a, a
		}
	}
	glyph.offset, glyph.w, glyph.h, glyph.ax, glyph.ay = minPx, w, h, ax, ay
	return glyph
}

func (f *fontFace) glyph(r rune) faceGlyph {
	if g, ok := f.glyphs[r]; ok {
		return g
	}
	switch {
	case r == '\t':
		return faceGlyph{advance: tabSize * f.glyphs[' '].advance}
	case r == '\r' || (r >= 0x200b && r <= 0x200f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2060 && r <= 0x206f) || r == 0xfeff:
		return faceGlyph{}
	}
	return f.replacement
}

// uiFont is the HUD's texture (glyph atlas plus the white pixel) and the two text faces.
type uiFont struct {
	Width, Height uint32
	Pixels        []byte
	body, heading *fontFace
}

func newUIFont() *uiFont {
	atlas := &uiAtlas{width: 512, height: 64}
	atlas.pixels = make([]byte, atlas.width*atlas.height*4)
	atlas.allocate(1, 1)
	copy(atlas.pixels, []byte{255, 255, 255, 255})
	// Without the font, text takes egui's line heights but draws nothing.
	font := &uiFont{body: &fontFace{rowHeight: 14.375, ascent: 11.65625}, heading: &fontFace{rowHeight: 20.6875, ascent: 16.78125}}
	if f, err := parseTTF(ubuntuLight); err == nil {
		font.body = newFontFace(f, atlas, bodySize)
		font.heading = newFontFace(f, atlas, headingSize)
	}
	used := atlas.cursorY + atlas.rowHeight
	font.Width, font.Height = uint32(atlas.width), uint32(max(used, 1))
	font.Pixels = atlas.pixels[:atlas.width*int(font.Height)*4]
	return font
}

func (f *uiFont) whiteUV() [2]float32 { return [2]float32{0, 0} }
