package bedrock

import (
	"image/color"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// A shape that the server draws into the world. Updates change only what they
// carry, so each part keeps its last value.
type shape struct {
	id        uint64
	kind      uint8
	dimension *int32
	attached  *int64
	location  vec
	scale     float32
	rotation  vec
	until     float64
	reach     float32
	color     color.RGBA
	data      protocol.ShapeData
}

const (
	maxShapes      = 1 << 14
	maxShapeSides  = 64
	shapeLineWidth = 2
	// The size of a name tag's pixel in the world, and that of a text shape at
	// scale 1, where a line of ten pixels is 0.26607 blocks high.
	textPixel  = .025
	shapePixel = .0266071
	// shapeRise is how far every line after the first lifts a text shape.
	shapeRise = .125
)

var shapeNames = [...]string{"line", "box", "sphere", "circle", "text", "arrow", "cylinder", "pyramid", "ellipsoid", "cone"}

func (s *session) setShapes(list []protocol.PrimitiveShape) {
	if s.shapes == nil {
		s.shapes = map[uint64]*shape{}
	}
	for _, p := range list {
		kind, ok := p.Type.Value()
		if !ok {
			delete(s.shapes, p.NetworkID)
			continue
		}
		if int(kind) >= len(shapeNames) {
			s.problem("shape %d of unknown type %d", p.NetworkID, kind)
			continue
		}
		x := s.shapes[p.NetworkID]
		if x == nil || x.kind != kind {
			if x == nil && len(s.shapes) >= maxShapes {
				s.problem("more than %d shapes", maxShapes)
				continue
			}
			x = &shape{id: p.NetworkID, kind: kind, scale: 1, color: color.RGBA{255, 255, 255, 255}}
			s.shapes[p.NetworkID] = x
		}
		x.merge(p, float64(s.tick)*tickSeconds)
	}
}

func (x *shape) merge(p protocol.PrimitiveShape, now float64) {
	if v, ok := p.DimensionID.Value(); ok {
		x.dimension = &v
	}
	if v, ok := p.AttachedToEntityID.Value(); ok {
		x.attached = &v
	}
	if v, ok := p.Location.Value(); ok {
		x.location = finiteVec(v)
	}
	if v, ok := p.Scale.Value(); ok {
		x.scale = float32(max(-256, min(256, finite(float64(v)))))
	}
	if v, ok := p.Rotation.Value(); ok {
		x.rotation = finiteVec(v)
	}
	if v, ok := p.TotalTimeLeft.Value(); ok {
		x.until = 0
		if v > 0 {
			x.until = now + finite(float64(v))
		}
	}
	setOptional(&x.reach, p.MaxRenderDistance)
	setOptional(&x.color, p.Colour)
	if _, same := p.ExtraShapeData.(*protocol.LastShape); p.ExtraShapeData != nil && !same {
		x.data = p.ExtraShapeData
		if t, ok := x.data.(*protocol.TextShape); ok {
			t.Text = clip(t.Text, 4096)
		}
	}
}

// stepShapes drops the shapes whose time is over.
func (s *session) stepShapes() {
	now := float64(s.tick) * tickSeconds
	for id, x := range s.shapes {
		if x.until > 0 && now >= x.until {
			delete(s.shapes, id)
		}
	}
	kept := s.markers[:0]
	for _, m := range s.markers {
		if now < m.until {
			kept = append(kept, m)
		}
	}
	s.markers = kept
}

func (s *session) shapeOrigin(x *shape) (vec, bool) {
	if x.dimension != nil && *x.dimension != s.data.Dimension {
		return vec{}, false
	}
	if x.attached == nil || *x.attached == 0 || *x.attached == -1 {
		return x.location, true
	}
	a := s.riderOf(*x.attached)
	if a == nil {
		return vec{}, false
	}
	return s.feetOf(a).Add(x.location), true
}

func sides(n byte, fallback int) int {
	if n == 0 {
		return fallback
	}
	return max(3, min(maxShapeSides, int(n)))
}

// outline gives the lines of a shape around its location.
func (x *shape) outline() [][2]mgl64.Vec3 {
	var out [][2]mgl64.Vec3
	line := func(a, b mgl64.Vec3) { out = append(out, [2]mgl64.Vec3{a, b}) }
	ring := func(n int, at func(sin, cos float64) mgl64.Vec3) {
		previous := at(0, 1)
		for i := 1; i <= n; i++ {
			sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(n))
			next := at(sin, cos)
			line(previous, next)
			previous = next
		}
	}
	ball := func(n int, r mgl64.Vec3) {
		ring(n, func(sin, cos float64) mgl64.Vec3 { return mgl64.Vec3{r[0] * cos, r[1] * sin, 0} })
		ring(n, func(sin, cos float64) mgl64.Vec3 { return mgl64.Vec3{r[0] * cos, 0, r[2] * sin} })
		ring(n, func(sin, cos float64) mgl64.Vec3 { return mgl64.Vec3{0, r[1] * cos, r[2] * sin} })
	}
	num := func(f float32) float64 { return max(-1e4, min(1e4, finite(float64(f)))) }
	switch x.kind {
	case protocol.PrimitiveShapeBox:
		size := mgl64.Vec3{1, 1, 1}
		if d, ok := x.data.(*protocol.BoxShape); ok {
			size = mgl64.Vec3{num(d.BoxBound[0]), num(d.BoxBound[1]), num(d.BoxBound[2])}
		}
		for i := range 8 {
			for k := range 3 {
				if i&(1<<k) != 0 {
					continue
				}
				a := mgl64.Vec3{float64(i&1) * size[0], float64(i>>1&1) * size[1], float64(i>>2&1) * size[2]}
				b := a
				b[k] = size[k]
				line(a, b)
			}
		}
	case protocol.PrimitiveShapeSphere:
		n := 20
		if d, ok := x.data.(*protocol.SphereShape); ok {
			n = sides(d.Segments, 20)
		}
		ball(n, mgl64.Vec3{1, 1, 1})
	case protocol.PrimitiveShapeCircle:
		n := 20
		if d, ok := x.data.(*protocol.SphereShape); ok {
			n = sides(d.Segments, 20)
		}
		ring(n, func(sin, cos float64) mgl64.Vec3 { return mgl64.Vec3{cos, sin, 0} })
	case protocol.PrimitiveShapeCylinder:
		if d, ok := x.data.(*protocol.CylinderShape); ok {
			n, h := sides(d.NumSegments, 20), num(d.Height)
			foot := func(sin, cos float64) mgl64.Vec3 {
				return mgl64.Vec3{num(d.RadiusX[0]) * cos, 0, num(d.RadiusZ[0]) * sin}
			}
			top := func(sin, cos float64) mgl64.Vec3 {
				return mgl64.Vec3{num(d.RadiusX[1]) * cos, h, num(d.RadiusZ[1]) * sin}
			}
			ring(n, foot)
			ring(n, top)
			for i := range n {
				sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(n))
				line(foot(sin, cos), top(sin, cos))
			}
		}
	case protocol.PrimitiveShapePyramid:
		if d, ok := x.data.(*protocol.PyramidShape); ok {
			w, h := num(d.Width)/2, num(d.Height)
			depth := w
			if v, ok := d.Depth.Value(); ok {
				depth = num(v) / 2
			}
			base := [4]mgl64.Vec3{{-w, 0, -depth}, {w, 0, -depth}, {w, 0, depth}, {-w, 0, depth}}
			for i := range base {
				line(base[i], base[(i+1)%4])
				line(base[i], mgl64.Vec3{0, h, 0})
			}
		}
	case protocol.PrimitiveShapeEllipsoid:
		if d, ok := x.data.(*protocol.EllipsoidShape); ok {
			ball(sides(d.SegmentsPerAxis, 20), mgl64.Vec3{num(d.Radii[0]), num(d.Radii[1]), num(d.Radii[2])})
		}
	case protocol.PrimitiveShapeCone:
		if d, ok := x.data.(*protocol.ConeShape); ok {
			n := sides(d.NumSegments, 20)
			foot := func(sin, cos float64) mgl64.Vec3 { return mgl64.Vec3{num(d.Radii[0]) * cos, 0, num(d.Radii[1]) * sin} }
			ring(n, foot)
			for i := range n {
				sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(n))
				line(foot(sin, cos), mgl64.Vec3{0, num(d.Height), 0})
			}
		}
	}
	return out
}

// Lines and arrows end at a place in the world, not at one beside their start.
func (x *shape) ends(origin vec) [][2]vec {
	switch d := x.data.(type) {
	case *protocol.LineShape:
		end := finiteVec(d.LineEndLocation).Add(origin.Sub(x.location))
		return [][2]vec{{origin, end}}
	case *protocol.ArrowShape:
		end := origin.Add(vec{0, 1, 0})
		if v, ok := d.ArrowEndLocation.Value(); ok {
			end = finiteVec(v).Add(origin.Sub(x.location))
		}
		length, radius, n := float32(1), float32(.5), 4
		setOptional(&length, d.ArrowHeadLength)
		setOptional(&radius, d.ArrowHeadRadius)
		if v, ok := d.Segments.Value(); ok {
			n = sides(v, 4)
		}
		out := [][2]vec{{origin, end}}
		along := end.Sub(origin)
		if along.Len() < 1e-6 {
			return out
		}
		along = along.Normalize()
		side := along.Cross(vec{0, 1, 0})
		if side.Len() < 1e-3 {
			side = along.Cross(vec{1, 0, 0})
		}
		side = side.Normalize()
		other := along.Cross(side)
		neck := end.Sub(along.Mul(length * x.scale))
		var previous vec
		for i := 0; i <= n; i++ {
			sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(n))
			p := neck.Add(side.Mul(float32(cos) * radius * x.scale)).Add(other.Mul(float32(sin) * radius * x.scale))
			if i > 0 {
				out = append(out, [2]vec{previous, p}, [2]vec{p, end})
			}
			previous = p
		}
		return out
	}
	return nil
}

func (s *session) drawShapes(f *frame) {
	for _, id := range slices.Sorted(maps.Keys(s.shapes)) {
		x := s.shapes[id]
		origin, ok := s.shapeOrigin(x)
		if !ok || x.reach > 0 && origin.Sub(f.cam.eye).Len() > x.reach {
			continue
		}
		if t, isText := x.data.(*protocol.TextShape); isText || x.kind == protocol.PrimitiveShapeText {
			if t != nil {
				s.drawTextShape(f, x, t, origin)
			}
			continue
		}
		p := paint{mode: paintBlend, color: [4]float64{float64(x.color.R) / 255, float64(x.color.G) / 255, float64(x.color.B) / 255, float64(x.color.A) / 255}}
		width := shapeWidth(f)
		for _, l := range x.ends(origin) {
			f.line(l[0], l[1], width, p)
		}
		turn := rotation(mgl64.Vec3{float64(x.rotation[0]), float64(x.rotation[1]), float64(x.rotation[2])})
		place := func(v mgl64.Vec3) vec {
			v = turn.Mul4x1(v.Mul(float64(x.scale)).Vec4(0)).Vec3()
			return origin.Add(vec{float32(v[0]), float32(v[1]), float32(v[2])})
		}
		for _, l := range x.outline() {
			f.line(place(l[0]), place(l[1]), width, p)
		}
	}
	s.drawMarkers(f)
}

func shapeWidth(f *frame) float64 { return max(1, math.Round(float64(f.h)/540*shapeLineWidth)) }

// A text is a plate with its letters before it. It turns to the camera unless
// it has a rotation of its own.
func (s *session) drawTextShape(f *frame, x *shape, t *protocol.TextShape, origin vec) {
	back := color.RGBA{0, 0, 0, 64}
	setOptional(&back, t.BackgroundColour)
	gap := lineHeight - glyphHeight
	if t.LineGapHeight > 0 {
		// The gap is in blocks and comes to the usual one.
		gap += int(max(0, min(256, math.Round(float64(t.LineGapHeight)/shapePixel))))
	}
	p := plate{text: t.Text, at: origin, right: f.cam.right, up: f.cam.up, size: shapePixel * x.scale, alpha: float64(x.color.A) / 255, gap: gap,
		color: uint32(x.color.R)<<16 | uint32(x.color.G)<<8 | uint32(x.color.B), back: back, hangs: true}
	// Without the depth test a text shows through walls.
	p.through = !t.DepthTest
	// Every line after the first lifts the text, whatever its size and rotation.
	p.at[1] += float32(min(strings.Count(t.Text, "\n"), 64)) * shapeRise
	if !t.UseRotation {
		// A back turns to the camera as well, so its letters are seen in the mirror
		// behind those of the front.
		s.drawPlate(f, p)
		if t.ShowBackface || t.ShowBackfaceText {
			p.right, p.noPlate, p.noText = p.right.Mul(-1), !t.ShowBackface, !t.ShowBackfaceText
			s.drawPlate(f, p)
		}
		return
	}
	turn := rotation(mgl64.Vec3{float64(x.rotation[0]), float64(x.rotation[1]), float64(x.rotation[2])})
	to := func(v mgl64.Vec3) vec {
		v = turn.Mul4x1(v.Vec4(0)).Vec3()
		return vec{float32(v[0]), float32(v[1]), float32(v[2])}
	}
	// A text that is not turned is read by who looks along +Z.
	p.right, p.up = to(mgl64.Vec3{-1, 0, 0}), to(mgl64.Vec3{0, 1, 0})
	if p.right.Cross(p.up).Dot(f.cam.eye.Sub(p.at)) < 0 {
		p.noPlate, p.noText = !t.ShowBackface, !t.ShowBackfaceText
	}
	s.drawPlate(f, p)
}

// A plate is a text that stands in the world. Both of its sides can be seen, so
// from behind it is mirrored.
type plate struct {
	text      string
	at        vec
	right, up vec
	size      float32
	color     uint32
	alpha     float64
	gap       int
	back      color.RGBA
	through   bool
	// hangs puts the top of the letters at the place, and not their middle.
	hangs bool
	// noPlate and noText leave a part out.
	noPlate, noText bool
}

func (s *session) drawPlate(f *frame, p plate) {
	t := s.assets.textImage(p.text, p.color, p.gap, s.tick)
	middle := t.h / 2
	if p.hangs {
		middle = 0
	}
	// corners are those of a part of the text, from its top left in its pixels.
	corners := func(x0, y0, x1, y1 float64, lift float32) [4]vec {
		at := func(x, y float64) vec {
			return p.at.Add(p.right.Cross(p.up).Mul(lift)).Add(p.right.Mul(float32(x-t.w/2) * p.size)).Sub(p.up.Mul(float32(y-middle) * p.size))
		}
		return [4]vec{at(x0, y0), at(x1, y0), at(x1, y1), at(x0, y1)}
	}
	if !p.noPlate && p.back.A > 0 {
		f.quad(corners(-1, -1, t.w+1, t.h+1, 0), [4][2]float32{}, paint{mode: paintBlend, through: p.through,
			color: [4]float64{float64(p.back.R) / 255, float64(p.back.G) / 255, float64(p.back.B) / 255, float64(p.back.A) / 255}})
	}
	if !p.noText {
		tw, th := float32(t.im.Rect.Dx()), float32(t.im.Rect.Dy())
		f.quad(corners(t.x, t.y, t.x+float64(tw)/t.k, t.y+float64(th)/t.k, .004), [4][2]float32{{0, 0}, {tw, 0}, {tw, th}, {0, th}},
			paint{tex: t.im, mode: paintBlend, through: p.through, color: [4]float64{1, 1, 1, p.alpha}})
	}
}

// Debug markers are cubes with a text above them, for some time.
type marker struct {
	text  string
	at    vec
	color color.RGBA
	until float64
}

func (s *session) debugMarker(p *packet.ClientBoundDebugRenderer) {
	if p.Type == packet.ClientBoundDebugRendererClear {
		s.markers = nil
		return
	}
	d, ok := p.Data.Value()
	if !ok || len(s.markers) >= 1024 {
		return
	}
	s.markers = append(s.markers, marker{clip(d.Text, 1024), finiteVec(d.Position), d.Colour, float64(s.tick)*tickSeconds + float64(min(d.Duration, 3600_000))/1000})
}

func (s *session) drawMarkers(f *frame) {
	for _, m := range s.markers {
		x := shape{kind: protocol.PrimitiveShapeBox, data: &protocol.BoxShape{BoxBound: vec{1, 1, 1}}}
		p := paint{mode: paintBlend, color: [4]float64{float64(m.color.R) / 255, float64(m.color.G) / 255, float64(m.color.B) / 255, float64(m.color.A) / 255}}
		corner := m.at.Sub(vec{.5, .5, .5})
		for _, l := range x.outline() {
			to := func(v mgl64.Vec3) vec { return corner.Add(vec{float32(v[0]), float32(v[1]), float32(v[2])}) }
			f.line(to(l[0]), to(l[1]), shapeWidth(f), p)
		}
		s.drawPlate(f, plate{text: m.text, at: m.at.Add(vec{0, .9, 0}), right: f.cam.right, up: f.cam.up, size: textPixel, color: 0xffffff, alpha: 1, gap: 2,
			back: color.RGBA{0, 0, 0, 64}})
	}
}

func (s *session) shapesState() []object {
	out := make([]object, 0, min(len(s.shapes), 256))
	now := float64(s.tick) * tickSeconds
	for _, id := range slices.Sorted(maps.Keys(s.shapes)) {
		if len(out) == 256 {
			break
		}
		x := s.shapes[id]
		row := object{"id": formatNumber(float64(x.id)), "type": shapeNames[x.kind], "location": x.location, "scale": x.scale, "rotation": x.rotation,
			"color": x.color}
		if at, ok := s.shapeOrigin(x); ok {
			row["position"] = at
		}
		if x.until > 0 {
			row["seconds_left"] = round3(x.until - now)
		}
		if x.reach > 0 {
			row["max_distance"] = x.reach
		}
		if x.attached != nil {
			row["attached_to"] = formatID(*x.attached)
		}
		if x.dimension != nil {
			row["dimension"] = *x.dimension
		}
		switch d := x.data.(type) {
		case *protocol.TextShape:
			row["text"], row["use_rotation"], row["depth_test"] = d.Text, d.UseRotation, d.DepthTest
			row["show_backface"], row["show_backface_text"] = d.ShowBackface, d.ShowBackfaceText
			if c, ok := d.BackgroundColour.Value(); ok {
				row["background"] = c
			}
		case *protocol.LineShape:
			row["end"] = d.LineEndLocation
		case *protocol.ArrowShape:
			if v, ok := d.ArrowEndLocation.Value(); ok {
				row["end"] = v
			}
		case *protocol.BoxShape:
			row["bound"] = d.BoxBound
		}
		out = append(out, row)
	}
	return out
}
