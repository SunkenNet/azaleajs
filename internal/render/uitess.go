package render

import (
	"math"
	"slices"
	"strconv"
)

// The HUD shapes are tessellated as epaint 0.32 does it at one pixel per point, feathering edges over one pixel,
// so the triangles (and so the pixels) match the Rust renderer's egui output.

const featherWidth = 1

type uiRect struct{ min, max pt }

func (r uiRect) width() float32  { return r.max.X - r.min.X }
func (r uiRect) height() float32 { return r.max.Y - r.min.Y }

func (r uiRect) expand(v float32) uiRect {
	return uiRect{pt{r.min.X - v, r.min.Y - v}, pt{r.max.X + v, r.max.Y + v}}
}

func (r uiRect) translate(d pt) uiRect { return uiRect{r.min.add(d), r.max.add(d)} }

func (r uiRect) roundToPixels() uiRect {
	return uiRect{pt{roundPx(r.min.X), roundPx(r.min.Y)}, pt{roundPx(r.max.X), roundPx(r.max.Y)}}
}

type uiStroke struct {
	width float32
	color rgba
}

func (s uiStroke) empty() bool { return s.width <= 0 || s.color == rgba{} }

type strokeKind int

const (
	strokeInside strokeKind = iota
	strokeMiddle
	strokeOutside
)

// rectShape is epaint's RectShape with one corner radius for all corners.
type rectShape struct {
	rect   uiRect
	radius uint8
	fill   rgba
	stroke uiStroke
	kind   strokeKind
	blur   float32
}

type pathPoint struct{ pos, normal pt }

// The quarter-circle tables are epaint's precomputed vertices; CIRCLE_16 has hand-edited entries, so it is copied.
var (
	circle8  = []pt{{1, 0}, {0.707107, 0.707107}, {0, 1}, {-0.707107, 0.707107}, {-1, 0}, {-0.707107, -0.707107}, {0, -1}, {0.707107, -0.707107}, {1, 0}}
	circle16 = []pt{
		{1, 0}, {0.923880, 0.382683}, {0.707107, 0.707107}, {0.382683, 0.923880}, {0, 1}, {-0.382684, 0.923880},
		{-0.707107, 0.707107}, {-0.923880, 0.382683}, {-1, 0}, {-0.923880, -0.382683}, {-0.707107, -0.707107},
		{-0.382684, -0.923880}, {0, -1}, {0.382684, -0.923879}, {0.707107, -0.707107}, {0.923880, -0.382683}, {1, 0},
	}
	circle32, circle64, circle128 = circleTable(32), circleTable(64), circleTable(128)
)

func circleTable(n int) []pt {
	sixDigits := func(v float64) float32 {
		f, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'f', 6, 64), 32)
		return float32(f)
	}
	out := make([]pt, n+1)
	for i := range out {
		angle := 2 * math.Pi * float64(i) / float64(n)
		out[i] = pt{sixDigits(math.Cos(angle)), sixDigits(math.Sin(angle))}
	}
	return out
}

func addCircleQuadrant(path []pt, center pt, radius float32, quadrant int) []pt {
	var table []pt
	switch {
	case radius <= 0:
		return append(path, center)
	case radius <= 2:
		table = circle8
	case radius <= 5:
		table = circle16
	case radius < 18:
		table = circle32
	case radius < 50:
		table = circle64
	default:
		table = circle128
	}
	step := (len(table) - 1) / 4
	for _, n := range table[quadrant*step : quadrant*step+step+1] {
		path = append(path, center.add(n.mul(radius)))
	}
	return path
}

func roundedRectangle(r uiRect, radius float32) []pt {
	radius = max(min(radius, min(r.width()*0.5, r.height()*0.5)), 0)
	if radius == 0 {
		return []pt{r.min, {r.max.X, r.min.Y}, r.max, {r.min.X, r.max.Y}}
	}
	const f32Epsilon = 1.1920929e-07
	eps := f32Epsilon * max(r.width(), r.height())
	path := addCircleQuadrant(nil, pt{r.max.X - radius, r.max.Y - radius}, radius, 0)
	if r.width() <= radius+radius+eps {
		path = path[:len(path)-1]
	}
	path = addCircleQuadrant(path, pt{r.min.X + radius, r.max.Y - radius}, radius, 1)
	if r.height() <= radius+radius+eps {
		path = path[:len(path)-1]
	}
	path = addCircleQuadrant(path, pt{r.min.X + radius, r.min.Y + radius}, radius, 2)
	if r.width() <= radius+radius+eps {
		path = path[:len(path)-1]
	}
	path = addCircleQuadrant(path, pt{r.max.X - radius, r.min.Y + radius}, radius, 3)
	if r.height() <= radius+radius+eps {
		path = path[:len(path)-1]
	}
	return path
}

func lineLoop(points []pt) []pathPoint {
	n := len(points)
	out := make([]pathPoint, 0, n)
	n0 := points[0].sub(points[n-1]).normalized().rot90()
	for i := range n {
		n1 := points[(i+1)%n].sub(points[i]).normalized().rot90()
		if n0 == (pt{}) {
			n0 = n1
		} else if n1 == (pt{}) {
			n1 = n0
		}
		normal := n0.add(n1).div(2)
		out = append(out, pathPoint{points[i], normal.div(normal.lengthSq())})
		n0 = n1
	}
	return out
}

func cwSignedArea(path []pathPoint) float64 {
	if len(path) == 0 {
		return 0
	}
	previous := path[len(path)-1].pos
	area := 0.0
	for _, p := range path {
		area += float64(previous.X*p.pos.Y - p.pos.X*previous.Y)
		previous = p.pos
	}
	return area
}

func reversePath(path []pathPoint) {
	slices.Reverse(path)
	for i := range path {
		path[i].normal = path[i].normal.neg()
	}
}

func (p *uiPainter) fillClosedPath(feather float32, path []pathPoint, fill rgba) {
	n := uint32(len(path))
	if fill == (rgba{}) || n < 3 {
		return
	}
	if cwSignedArea(path) < 0 {
		reversePath(path)
	}
	inner := uint32(len(p.Vertices))
	outer := inner + 1
	for i := uint32(2); i < n; i++ {
		p.triangle(inner+2*(i-1), inner, inner+2*i)
	}
	i0 := n - 1
	for i1 := range n {
		point := path[i1]
		dm := point.normal.mul(0.5 * feather)
		p.vertex(point.pos.sub(dm), fill)
		p.vertex(point.pos.add(dm), rgba{})
		p.triangle(inner+i1*2, inner+i0*2, outer+2*i0)
		p.triangle(outer+i0*2, outer+i1*2, inner+2*i1)
		i0 = i1
	}
}

// strokeAndFillPath is epaint's stroke_and_fill_path for strokes at least as wide as the feathering, which is all
// the HUD draws.
func (p *uiPainter) strokeAndFillPath(feather float32, path []pathPoint, closed bool, stroke uiStroke, kind strokeKind, fill rgba) {
	n := uint32(len(path))
	if n < 2 {
		return
	}
	if stroke.width == 0 {
		p.fillClosedPath(feather, path, fill)
		return
	}
	if fill != (rgba{}) && cwSignedArea(path) < 0 {
		reversePath(path)
	}
	// The path is moved so the stroke is centred on it; without stroke colour, so the fill stops at the stroke.
	shift := float32(kind-strokeMiddle) * 0.5 * stroke.width
	if stroke.color == (rgba{}) {
		shift -= 0.5 * stroke.width
	}
	for i := range path {
		path[i].pos = path[i].pos.add(path[i].normal.mul(shift))
	}
	if stroke.color == (rgba{}) {
		p.fillClosedPath(feather, path, fill)
		return
	}
	idx := uint32(len(p.Vertices))
	innerRad, outerRad := 0.5*(stroke.width-feather), 0.5*(stroke.width+feather)
	color := stroke.color
	quad := func(i0, i1 uint32) {
		p.triangle(idx+4*i0+0, idx+4*i0+1, idx+4*i1+0)
		p.triangle(idx+4*i0+1, idx+4*i1+0, idx+4*i1+1)
		p.triangle(idx+4*i0+1, idx+4*i0+2, idx+4*i1+1)
		p.triangle(idx+4*i0+2, idx+4*i1+1, idx+4*i1+2)
		p.triangle(idx+4*i0+2, idx+4*i0+3, idx+4*i1+2)
		p.triangle(idx+4*i0+3, idx+4*i1+2, idx+4*i1+3)
	}
	if closed {
		i0 := n - 1
		for i1 := range n {
			pos, normal := path[i1].pos, path[i1].normal
			p.vertex(pos.add(normal.mul(outerRad)), rgba{})
			p.vertex(pos.add(normal.mul(innerRad)), color)
			p.vertex(pos.sub(normal.mul(innerRad)), color)
			p.vertex(pos.sub(normal.mul(outerRad)), fill)
			quad(i0, i1)
			i0 = i1
		}
		if fill != (rgba{}) {
			for i := uint32(2); i < n; i++ {
				p.triangle(idx+3+4*(i-1), idx+3, idx+3+4*i)
			}
		}
		return
	}
	end := func(point pathPoint, back pt) {
		pos, normal := point.pos, point.normal
		p.vertex(pos.add(normal.mul(outerRad)).add(back), rgba{})
		p.vertex(pos.add(normal.mul(innerRad)), color)
		p.vertex(pos.sub(normal.mul(innerRad)), color)
		p.vertex(pos.sub(normal.mul(outerRad)).add(back), rgba{})
	}
	end(path[0], path[0].normal.rot90().mul(feather))
	p.triangle(idx+0, idx+1, idx+2)
	p.triangle(idx+0, idx+2, idx+3)
	i0 := uint32(0)
	for i1 := uint32(1); i1 < n-1; i1++ {
		pos, normal := path[i1].pos, path[i1].normal
		p.vertex(pos.add(normal.mul(outerRad)), rgba{})
		p.vertex(pos.add(normal.mul(innerRad)), color)
		p.vertex(pos.sub(normal.mul(innerRad)), color)
		p.vertex(pos.sub(normal.mul(outerRad)), rgba{})
		quad(i0, i1)
		i0 = i1
	}
	last := n - 1
	end(path[last], path[last].normal.rot90().neg().mul(feather))
	quad(i0, last)
	p.triangle(idx+4*last+0, idx+4*last+1, idx+4*last+2)
	p.triangle(idx+4*last+0, idx+4*last+2, idx+4*last+3)
}

func roundToPixelCenter(v float32) float32 { return roundPx(v-0.5) + 0.5 }

func isNearestIntegerOdd(v float32) bool {
	f := v*0.5 + 0.25
	return f-float32(math.Trunc(float64(f))) > 0.5
}

func (s uiStroke) roundCenterToPixel(v float32) float32 {
	if s.width <= 1 || isNearestIntegerOdd(s.width) {
		return roundToPixelCenter(v)
	}
	return roundPx(v)
}

func (p *uiPainter) lineSegment(a, b pt, stroke uiStroke) {
	if stroke.empty() {
		return
	}
	const quarter = 0.25 * featherWidth
	if a.X == b.X {
		a.X = stroke.roundCenterToPixel(a.X)
		b.X = a.X
		if a.Y < b.Y {
			a.Y, b.Y = roundToPixelCenter(a.Y+quarter), roundToPixelCenter(b.Y-quarter)
		} else {
			a.Y, b.Y = roundToPixelCenter(a.Y-quarter), roundToPixelCenter(b.Y+quarter)
		}
	}
	if a.Y == b.Y {
		a.Y = stroke.roundCenterToPixel(a.Y)
		b.Y = a.Y
		if a.X < b.X {
			a.X, b.X = roundToPixelCenter(a.X+quarter), roundToPixelCenter(b.X-quarter)
		} else {
			a.X, b.X = roundToPixelCenter(a.X-quarter), roundToPixelCenter(b.X+quarter)
		}
	}
	normal := b.sub(a).normalized().rot90()
	p.strokeAndFillPath(featherWidth, []pathPoint{{a, normal}, {b, normal}}, false, stroke, strokeMiddle, rgba{})
}

func (p *uiPainter) rectShape(s rectShape) {
	r, fill, stroke := s.rect, s.fill, s.stroke
	radius := float32(s.radius)
	if stroke.width == 0 {
		stroke.color = rgba{}
	}
	if !stroke.empty() {
		withStroke := r
		if s.kind == strokeOutside {
			withStroke = r.expand(stroke.width)
		}
		if min(withStroke.width(), withStroke.height()) <= 2*stroke.width+0.5*featherWidth {
			r, fill, stroke = withStroke, stroke.color, uiStroke{}
		}
	}
	if stroke.empty() {
		if r.width() <= 2*featherWidth {
			p.lineSegment(pt{(r.min.X + r.max.X) / 2, r.min.Y}, pt{(r.min.X + r.max.X) / 2, r.max.Y}, uiStroke{r.width(), fill})
			return
		}
		if r.height() <= 2*featherWidth {
			p.lineSegment(pt{r.min.X, (r.min.Y + r.max.Y) / 2}, pt{r.max.X, (r.min.Y + r.max.Y) / 2}, uiStroke{r.height(), fill})
			return
		}
	}
	r = r.roundToPixels()
	feather := float32(featherWidth)
	if feather < s.blur {
		const eps = 0.1
		blur := max(min(s.blur, min(r.width(), r.height())-eps-2*stroke.width), 0)
		radius += 0.5 * blur
		feather = max(feather, blur)
	}
	original := radius
	if s.kind == strokeOutside {
		r = r.expand(stroke.width)
		radius += stroke.width
	}
	if original != 0 {
		radius = max(radius+0.4, stroke.width+0.1)
	}
	path := lineLoop(roundedRectangle(r, radius))
	p.strokeAndFillPath(feather, path, true, stroke, strokeInside, fill)
}
