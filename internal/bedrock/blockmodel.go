package bedrock

import (
	"image"
	"math"
	"math/bits"
	"strings"

	"github.com/go-gl/mathgl/mgl64"
)

// A blockModel is how one block state is drawn, lit and bumped into: boxes with
// a paint on each side, or quads of a geometry, in blocks from its lowest corner.
type blockModel struct {
	boxes []drawBox
	quads []drawQuad
	// full is one cube that fills the block. solid also hides what is behind.
	full, solid bool
	liquid      string
	filter      uint8
	emission    uint8
	collision   []box
	selection   []box
	// animated models are made again when the tick changes.
	animated bool
	tick     uint64
	climb    bool
	problems []string
}

type drawBox struct {
	lo, hi [3]float32
	faces  [6]facePaint
}

// Faces of a block by axis and side.
const (
	sideWest = iota
	sideEast
	sideDown
	sideUp
	sideNorth
	sideSouth
)

var sideNames = [6]string{"west", "east", "down", "up", "north", "south"}

type facePaint struct {
	tex       *mipTexture
	color     [3]float32
	mode      paintMode
	dimming   bool
	occlusion float32
	hidden    bool
}

type drawQuad struct {
	corner vec
	u, v   vec
	// du and dv give a point's place along u and v.
	du, dv vec
	normal vec
	uv     [4][2]float32
	side   int
	face   facePaint
	double bool
}

// mipTexture has a texture at full size and ever smaller, for blocks far away.
type mipTexture struct{ levels []*image.NRGBA }

func newMips(im *image.NRGBA) *mipTexture {
	m := &mipTexture{levels: []*image.NRGBA{im}}
	for im.Rect.Dx() > 1 || im.Rect.Dy() > 1 {
		w, h := max(1, im.Rect.Dx()/2), max(1, im.Rect.Dy()/2)
		out := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				var sum [4]int
				for dy := range 2 {
					for dx := range 2 {
						o := im.PixOffset(im.Rect.Min.X+min(im.Rect.Dx()-1, 2*x+dx), im.Rect.Min.Y+min(im.Rect.Dy()-1, 2*y+dy))
						a := int(im.Pix[o+3])
						for k := range 3 {
							sum[k] += int(im.Pix[o+k]) * a
						}
						sum[3] += a
					}
				}
				o := out.PixOffset(x, y)
				if sum[3] > 0 {
					for k := range 3 {
						out.Pix[o+k] = uint8(sum[k] / sum[3])
					}
				}
				out.Pix[o+3] = uint8(sum[3] / 4)
			}
		}
		m.levels = append(m.levels, out)
		im = out
	}
	return m
}

// sample reads the texel at a place from 0 to 1, in the level whose texels are
// about as large as a pixel.
func (m *mipTexture) sample(u, v, texels float32) [4]uint8 {
	level := 0
	if texels > 1 {
		level = min(len(m.levels)-1, bits.Len32(uint32(texels))-1)
	}
	im := m.levels[level]
	w, h := im.Rect.Dx(), im.Rect.Dy()
	x, y := min(w-1, max(0, int(u*float32(w)))), min(h-1, max(0, int(v*float32(h))))
	var out [4]uint8
	copy(out[:], im.Pix[im.PixOffset(im.Rect.Min.X+x, im.Rect.Min.Y+y):])
	return out
}

func rgb(c uint32) [3]float32 {
	return [3]float32{float32(c>>16&255) / 255, float32(c>>8&255) / 255, float32(c&255) / 255}
}

// model gives the model of a block, made on first use.
func (s *session) model(id uint16) *blockModel {
	for int(id) >= len(s.models) {
		s.models = append(s.models, nil)
	}
	if m := s.models[id]; m != nil && (!m.animated || m.tick == s.tick) {
		return m
	}
	m := s.buildModel(s.stateOf(id))
	m.tick = s.tick
	s.models[id] = m
	for _, p := range m.problems {
		s.problem("%s", p)
	}
	return m
}

// blockModels are those of every state seen, for passes that run in parallel.
func (s *session) blockModels() []*blockModel {
	for id := range s.names {
		s.model(uint16(id))
	}
	return s.models
}

var emptyModel = &blockModel{}

func (s *session) buildModel(state blockState) *blockModel {
	if state.custom != nil {
		return s.customModel(state)
	}
	name := shortName(state.name)
	if name == "air" || name == "" {
		return emptyModel
	}
	m := &blockModel{filter: 15}
	shape := vanillaShape(name, state.props)
	m.collision, m.selection, m.climb = shape.collision, shape.selection, shape.climb
	m.emission = vanillaLight(name, state.props)
	base := materialColor(name)
	faces, textured := s.vanillaFaces(name, base, m)
	if name == "water" || name == "flowing_water" || name == "lava" || name == "flowing_lava" {
		m.liquid = strings.TrimPrefix(name, "flowing_")
		m.filter = 1
		if m.liquid == "water" && !textured {
			for i := range faces {
				faces[i].mode = paintBlend
			}
		}
		if m.liquid == "lava" {
			m.emission = 15
		}
		level := nbtInt(state.props["liquid_depth"], 0)
		top := float32(8-level&7) / 9
		if level >= 8 {
			top = 1
		}
		m.boxes = []drawBox{{hi: [3]float32{1, top, 1}, faces: faces}}
		return m
	}
	if base == 0 && !textured {
		// Grass and ferns only show when a pack has a texture for them.
		m.filter = 0
		return m
	}
	if shape.cross {
		m.filter = 0
		for i := range faces {
			if faces[i].mode == paintOpaque {
				faces[i].mode = paintCutout
			}
		}
		m.quads = crossQuads(faces[sideNorth], !textured)
		return m
	}
	if m.quads = decorQuads(name, state.props); m.quads == nil {
		m.quads = slimQuads(name, state.props, faces)
	}
	if m.quads != nil {
		m.filter = 0
		return m
	}
	for _, b := range shape.draw {
		m.boxes = append(m.boxes, newDrawBox(b, faces))
	}
	m.full = len(shape.draw) == 1 && shape.draw[0] == unitBox
	see := false
	for _, f := range faces {
		see = see || f.mode != paintOpaque
	}
	m.solid = m.full && !see
	if !m.solid {
		m.filter = 0
		if strings.Contains(name, "leaves") {
			m.filter = 1
		}
	}
	return m
}

func newDrawBox(b box, faces [6]facePaint) drawBox {
	d := drawBox{faces: faces}
	for i := range 3 {
		d.lo[i], d.hi[i] = float32(b.Min[i]), float32(b.Max[i])
	}
	return d
}

// Blocks whose textures are grey in every pack and take their colour from the biome.
func vanillaTint(name string, side int) string {
	switch {
	case name == "grass_block" && side == sideUp, name == "short_grass", name == "tall_grass", name == "fern", name == "large_fern", name == "sugar_cane":
		return "grass"
	case name == "birch_leaves":
		return "birch_foliage"
	case name == "spruce_leaves":
		return "evergreen_foliage"
	case name == "cherry_leaves", name == "azalea_leaves", name == "azalea_leaves_flowered", name == "pale_oak_leaves":
		return "none"
	case strings.HasSuffix(name, "leaves"), name == "vine":
		return "default_foliage"
	case name == "water", name == "flowing_water":
		return "water"
	}
	return "none"
}

// vanillaFaces paints a block of the game with its pack's textures, or with one
// colour where no pack has any.
func (s *session) vanillaFaces(name string, base uint32, m *blockModel) ([6]facePaint, bool) {
	var faces [6]facePaint
	textured := false
	flat := base
	if c, ok := s.assets.blockColor(name, s.tick); ok && base != 0 {
		flat = c
	}
	for side := range faces {
		faces[side] = facePaint{color: rgb(flat), dimming: true, occlusion: 1}
		tex, mode, animated := s.assets.blockFace(name, side, s.tick)
		if tex == nil {
			continue
		}
		textured = true
		m.animated = m.animated || animated
		faces[side] = facePaint{tex: tex, mode: mode, color: s.tintColor(vanillaTint(name, side)), dimming: true, occlusion: 1}
	}
	return faces, textured
}

// The colours that the biome gives to grass, leaves and water. They are those
// of plains unless the server or a pack says otherwise.
var tintColors = map[string]uint32{"grass": 0x91bd59, "default_foliage": 0x77ab2f, "birch_foliage": 0x80a755, "evergreen_foliage": 0x619961,
	"dry_foliage": 0xa37546, "water": 0x44aff5}

func (s *session) tintColor(method string) [3]float32 {
	c, ok := tintColors[method]
	if !ok {
		return [3]float32{1, 1, 1}
	}
	if set, ok := s.biomeColor(method); ok {
		c = set
	}
	return rgb(c)
}

func crossQuads(f facePaint, thin bool) []drawQuad {
	f.dimming, f.occlusion = false, 0
	lo, hi := .1464, .8536
	height := 1.0
	if thin {
		// Without a texture a plant is a low coloured tuft.
		lo, hi, height = .35, .65, .6
	}
	var out []drawQuad
	for _, x := range [2][2]float64{{lo, hi}, {hi, lo}} {
		out = append(out, newDrawQuad([4]mgl64.Vec3{{x[0], height, lo}, {x[1], height, hi}, {x[1], 0, hi}, {x[0], 0, lo}},
			[4][2]float32{{0, 0}, {1, 0}, {1, 1}, {0, 1}}, f, true))
	}
	return out
}

func newDrawQuad(c [4]mgl64.Vec3, uv [4][2]float32, f facePaint, double bool) drawQuad {
	u, v := c[1].Sub(c[0]), c[3].Sub(c[0])
	n := v.Cross(u)
	area := n.Dot(n)
	q := drawQuad{uv: uv, face: f, double: double}
	to := func(x mgl64.Vec3) vec { return vec{float32(x[0]), float32(x[1]), float32(x[2])} }
	q.corner, q.u, q.v = to(c[0]), to(u), to(v)
	if area > 0 {
		// du and dv are the dual of u and v in the quad's plane.
		q.du, q.dv = to(n.Cross(v).Mul(-1/area)), to(n.Cross(u).Mul(1/area))
		n = n.Normalize()
		q.normal = to(n)
	}
	q.side = nearestSide(n)
	return q
}

func nearestSide(n mgl64.Vec3) int {
	axis := 0
	for i := 1; i < 3; i++ {
		if math.Abs(n[i]) > math.Abs(n[axis])+1e-9 {
			axis = i
		}
	}
	if n[axis] > 0 {
		return axis*2 + 1
	}
	return axis * 2
}

// Geometry faces in the order of faceNames, as sides of a block.
var geometrySides = [6]int{faceEast: sideEast, faceWest: sideWest, faceUp: sideUp, faceDown: sideDown, faceSouth: sideSouth, faceNorth: sideNorth}

const maxBlockQuads = 4096

func (s *session) customModel(state blockState) *blockModel {
	l := state.custom.look(state.index)
	m := &blockModel{filter: uint8(l.dampening), emission: uint8(l.light), collision: l.collision, selection: l.selection}
	paintFor := func(names ...string) (facePaint, bool) {
		mat, ok := l.material(names...)
		f := facePaint{color: [3]float32{1, 1, 1}, dimming: mat.Dimming, occlusion: float32(mat.Occlusion)}
		double := false
		switch {
		case strings.HasPrefix(mat.Method, "alpha_test"):
			f.mode = paintCutout
			double = !strings.Contains(mat.Method, "single_sided")
		case strings.HasPrefix(mat.Method, "blend"):
			f.mode = paintBlend
		case mat.Method == "double_sided":
			double = true
		}
		f.color = s.tintColor(mat.Tint)
		tex, animated := s.assets.terrainTexture(mat.Texture, s.tick)
		m.animated = m.animated || animated
		if tex == nil {
			f.color, f.mode = rgb(missingColor(l, state.name)), paintOpaque
			if ok {
				m.problems = append(m.problems, "block "+state.name+": texture "+mat.Texture+" is not in terrain_texture.json of any pack")
			}
			return f, double
		}
		f.tex = tex
		return f, double
	}
	if l.geometry == "minecraft:geometry.cross" {
		f, _ := paintFor()
		m.quads = crossQuads(f, false)
		return m
	}
	if l.fullCube() || strings.HasSuffix(l.geometry, "geometry.full_block") || l.geometry == "" {
		var faces [6]facePaint
		double := false
		for side, name := range sideNames {
			names := []string{name}
			if side != sideUp && side != sideDown {
				names = append(names, "side")
			}
			f, d := paintFor(names...)
			faces[side], double = f, double || d
		}
		if l.transform == mgl64.Ident4() {
			m.boxes, m.full = []drawBox{newDrawBox(unitBox, faces)}, true
			m.solid = true
			for _, f := range faces {
				m.solid = m.solid && f.mode == paintOpaque
			}
			return m
		}
		for side := range faces {
			m.quads = append(m.quads, transformQuad(sideCorners(side), l.transform, unitUV, faces[side], double))
		}
		m.solid = l.fullCube() && l.dampening == 15
		return m
	}
	g := s.assets.geometry(l.geometry)
	if g == nil {
		m.problems = append(m.problems, "block "+state.name+": geometry "+l.geometry+" is in no pack")
		f := facePaint{color: rgb(missingColor(l, state.name)), dimming: true, occlusion: 1}
		m.boxes = []drawBox{newDrawBox(unitBox, [6]facePaint{f, f, f, f, f, f})}
		m.full = true
		return m
	}
	s.geometryQuads(m, l, g, state, paintFor)
	return m
}

// A block without its texture shows the colour it has on a map.
func missingColor(l *blockLook, name string) uint32 {
	if c, ok := parseHex(l.mapColor); ok {
		return c & 0xffffff
	}
	return materialColor(shortName(name))
}

var unitUV = [4][2]float32{{0, 0}, {1, 0}, {1, 1}, {0, 1}}

// The corners of a cube's side from the texture's top left, seen from outside.
func sideCorners(side int) [4]mgl64.Vec3 {
	switch side {
	case sideWest:
		return [4]mgl64.Vec3{{0, 1, 0}, {0, 1, 1}, {0, 0, 1}, {0, 0, 0}}
	case sideEast:
		return [4]mgl64.Vec3{{1, 1, 1}, {1, 1, 0}, {1, 0, 0}, {1, 0, 1}}
	case sideDown:
		return [4]mgl64.Vec3{{0, 0, 1}, {1, 0, 1}, {1, 0, 0}, {0, 0, 0}}
	case sideUp:
		return [4]mgl64.Vec3{{0, 1, 0}, {1, 1, 0}, {1, 1, 1}, {0, 1, 1}}
	case sideNorth:
		return [4]mgl64.Vec3{{1, 1, 0}, {0, 1, 0}, {0, 0, 0}, {1, 0, 0}}
	}
	return [4]mgl64.Vec3{{0, 1, 1}, {1, 1, 1}, {1, 0, 1}, {0, 0, 1}}
}

// transformQuad turns, scales and moves a quad about the centre of its block.
func transformQuad(c [4]mgl64.Vec3, m mgl64.Mat4, uv [4][2]float32, f facePaint, double bool) drawQuad {
	half := mgl64.Vec3{.5, .5, .5}
	for i := range c {
		c[i] = m.Mul4x1(c[i].Sub(half).Vec4(1)).Vec3().Add(half)
	}
	return newDrawQuad(c, uv, f, double)
}

func (s *session) geometryQuads(m *blockModel, l *blockLook, g *geometry, state blockState, paintFor func(...string) (facePaint, bool)) {
	type painted struct {
		face   facePaint
		double bool
	}
	cache := map[string]painted{}
	get := func(names ...string) painted {
		key := strings.Join(names, "|")
		if p, ok := cache[key]; ok {
			return p
		}
		f, d := paintFor(names...)
		cache[key] = painted{f, d}
		return cache[key]
	}
	hidden := make([]bool, len(g.bones))
	bones := g.boneMatrices(identityPose(g))
	host := stateHost(state.props)
	for i, b := range g.bones {
		hidden[i] = b.parentIndex >= 0 && hidden[b.parentIndex]
		if v := l.visibility[b.name]; v != nil && !v.eval(&scope{host: host, variables: map[string]value{}}).truth() {
			hidden[i] = true
		}
		if hidden[i] {
			continue
		}
		for _, c := range b.cubes {
			cm := bones[i].Mul4(around(c.pivot, rotation(c.rotation)))
			for face, uv := range c.faces {
				if uv == nil || len(m.quads) >= maxBlockQuads {
					continue
				}
				p := get(c.instances[face], sideNames[geometrySides[face]])
				var corners [4]mgl64.Vec3
				for k, at := range faceCorners(face, c.from, c.to) {
					x := cm.Mul4x1(at.Vec4(1)).Vec3()
					corners[k] = mgl64.Vec3{x[0]/16 + .5, x[1] / 16, x[2]/16 + .5}
				}
				u0, v0, u1, v1 := float32(uv.u/g.texW), float32(uv.v/g.texH), float32((uv.u+uv.w)/g.texW), float32((uv.v+uv.h)/g.texH)
				coords := turnUV([4][2]float32{{u0, v0}, {u1, v0}, {u1, v1}, {u0, v1}}, c.turns[face])
				m.quads = append(m.quads, transformQuad(corners, l.transform, coords, p.face, p.double))
			}
		}
	}
	if len(m.quads) == 0 {
		m.problems = append(m.problems, "block "+state.name+": geometry "+l.geometry+" has nothing to draw")
	}
}

func turnUV(uv [4][2]float32, turns int) [4][2]float32 {
	var out [4][2]float32
	for i := range out {
		out[i] = uv[(i-turns+8)%4]
	}
	return out
}

// hitBox finds where a ray enters or leaves a box. The ray starts at from.
func hitBox(lo, hi [3]float32, from, ray vec) (near, far float32, side int) {
	near, far = float32(math.Inf(-1)), float32(math.Inf(1))
	for i := range 3 {
		if ray[i] == 0 {
			if from[i] < lo[i] || from[i] > hi[i] {
				return 1, 0, 0
			}
			continue
		}
		a, b := (lo[i]-from[i])/ray[i], (hi[i]-from[i])/ray[i]
		s := i * 2
		if a > b {
			a, b = b, a
			s++
		}
		if a > near {
			near, side = a, s
		}
		far = min(far, b)
	}
	return near, far, side
}

// Texture coordinates of a point on a side of a block.
func sideUV(side int, p vec) (float32, float32) {
	switch side {
	case sideWest:
		return p[2], 1 - p[1]
	case sideEast:
		return 1 - p[2], 1 - p[1]
	case sideDown:
		return p[0], 1 - p[2]
	case sideUp:
		return p[0], p[2]
	case sideNorth:
		return 1 - p[0], 1 - p[1]
	}
	return p[0], 1 - p[1]
}
