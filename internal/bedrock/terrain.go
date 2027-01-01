package bedrock

import (
	"math"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// Smooth lighting darkens each face corner by the solid blocks touching it,
// blended across the face. Levels follow the usual voxel occlusion curve.
var occlusionLight = [4]float64{.5, .7, .85, 1}

// tracer walks a ray through the blocks. Each worker of a frame has its own.
type tracer struct {
	s      *session
	models []*blockModel
	light  *lighting
	params tuning
	focal  float32
	low    int
	high   int
	// pieces are the see-through surfaces that the ray passed.
	pieces []tracePiece
	x, y   int
}

type tracePiece struct {
	idx   int
	depth float32
	color [3]float64
	alpha float64
	add   bool
}

func (s *session) newTracer(light *lighting, params tuning, focal float32) tracer {
	t := tracer{s: s, models: s.blockModels(), light: light, params: params, focal: focal, low: worldTop, high: worldBottom}
	// No ray can hit beyond the highest or lowest section with blocks.
	for _, col := range s.columns {
		for i := range col.sub {
			if col.sub[i] != nil || col.extra[i] != nil {
				t.low, t.high = min(t.low, i*16+worldBottom), max(t.high, i*16+16+worldBottom)
			}
		}
	}
	return t
}

// walk visits the cells along a ray in order. The ray is not normalised, so t
// is a depth along the view axis.
func walk(from, ray vec, limit float32, low, high int, visit func(x, y, z int, enter, leave float32, side int) bool) {
	var cell, step [3]int
	var next, delta vec
	for i, d := range ray {
		cell[i] = floor(from[i])
		if d == 0 {
			next[i] = math.MaxFloat32
			continue
		}
		if d > 0 {
			step[i] = 1
			delta[i] = 1 / d
			next[i] = (float32(cell[i]+1) - from[i]) / d
		} else {
			step[i] = -1
			delta[i] = -1 / d
			next[i] = (float32(cell[i]) - from[i]) / d
		}
	}
	at, side := float32(0), -1
	for range 4096 {
		if (cell[1] >= high && step[1] >= 0) || (cell[1] < low && step[1] <= 0) {
			return
		}
		axis := 0
		if next[1] < next[axis] {
			axis = 1
		}
		if next[2] < next[axis] {
			axis = 2
		}
		leave := next[axis]
		if cell[1] >= low && cell[1] < high && visit(cell[0], cell[1], cell[2], at, leave, side) {
			return
		}
		if at = leave; at > limit {
			return
		}
		cell[axis] += step[axis]
		next[axis] += delta[axis]
		side = axis*2 + boolInt(step[axis] < 0)
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

type surface struct {
	t     float32
	color [3]float64
	hit   bool
}

// trace finds the first opaque surface along a ray and collects what is see-through before it.
func (t *tracer) trace(eye, ray vec, idx int) surface {
	var out surface
	pos := protocol.ChunkPos{math.MinInt32, 0}
	var col *column
	liquid := t.s.liquidAt(floor(eye[0]), floor(eye[1]), floor(eye[2]))
	var behind uint16
	walk(eye, ray, viewDistance, t.low, t.high, func(x, y, z int, enter, leave float32, side int) bool {
		if key := (protocol.ChunkPos{int32(x >> 4), int32(z >> 4)}); key != pos {
			pos, col = key, t.s.columns[key]
		}
		if col == nil {
			behind, liquid = 0, ""
			return false
		}
		k := (y - worldBottom) >> 4
		at := blockIndex(x, y, z)
		var id, extra uint16
		if sub := col.sub[k]; sub != nil {
			id = sub[at]
		}
		if sub := col.extra[k]; sub != nil {
			extra = sub[at]
		}
		if id == 0 && extra == 0 {
			behind, liquid = 0, ""
			return false
		}
		local := vec{eye[0] - float32(x), eye[1] - float32(y), eye[2] - float32(z)}
		cell := [3]int{x, y, z}
		was := behind
		behind = id
		wet := liquid
		liquid = ""
		for _, each := range [2]uint16{id, extra} {
			if each == 0 {
				continue
			}
			m := t.models[each]
			if m.liquid != "" {
				liquid = m.liquid
				if wet != m.liquid && t.liquid(m, local, ray, cell, side, idx, &out) {
					return true
				}
				continue
			}
			if m.full && side >= 0 && len(m.boxes) == 1 {
				// Glass does not show the side between two of its own blocks.
				if !m.solid && was == each {
					continue
				}
				if t.face(&m.boxes[0].faces[side], local.Add(ray.Mul(enter)), ray, enter, cell, side, true, idx, &out) {
					return true
				}
				if m.solid {
					continue
				}
			}
			if t.partial(m, local, ray, cell, enter, leave, idx, &out) {
				return true
			}
		}
		return false
	})
	return out
}

// liquid draws the surface of water or lava where the ray goes into it.
func (t *tracer) liquid(m *blockModel, local, ray vec, cell [3]int, side, idx int, out *surface) bool {
	b := m.boxes[0]
	if t.s.liquidAt(cell[0], cell[1]+1, cell[2]) == m.liquid {
		b.hi[1] = 1
	}
	near, far, hit := hitBox(b.lo, b.hi, local, ray)
	if near >= far || near <= 0 {
		return false
	}
	return t.face(&b.faces[hit], local.Add(ray.Mul(near)), ray, near, cell, hit, false, idx, out)
}

// partial draws the boxes and quads of a block that does not fill its cell.
func (t *tracer) partial(m *blockModel, local, ray vec, cell [3]int, enter, leave float32, idx int, out *surface) bool {
	if !m.full {
		// Nearer boxes first, so that a clear one shows the next.
		var order [16]struct {
			near float32
			at   int
			side int
		}
		n := 0
		for i := range m.boxes {
			near, far, side := hitBox(m.boxes[i].lo, m.boxes[i].hi, local, ray)
			if near >= far || near <= 0 || n == len(order) {
				continue
			}
			j := n
			for ; j > 0 && order[j-1].near > near; j-- {
				order[j] = order[j-1]
			}
			order[j].near, order[j].at, order[j].side = near, i, side
			n++
		}
		for _, o := range order[:n] {
			if t.face(&m.boxes[o.at].faces[o.side], local.Add(ray.Mul(o.near)), ray, o.near, cell, o.side, false, idx, out) {
				return true
			}
		}
	}
	return false
}

// face shades the point where a ray meets a side of a block. It reports true
// when nothing behind it shows.
func (t *tracer) face(f *facePaint, p, ray vec, depth float32, cell [3]int, side int, smooth bool, idx int, out *surface) bool {
	if f.hidden || depth > viewDistance {
		return false
	}
	u, v := sideUV(side, p)
	color, alpha := [3]float64{255, 255, 255}, 1.0
	if f.tex != nil {
		texel := f.tex.sample(u, v, depth/t.focal*float32(f.tex.levels[0].Rect.Dx()))
		if f.mode == paintCutout && texel[3] < 128 {
			return false
		}
		color, alpha = [3]float64{float64(texel[0]), float64(texel[1]), float64(texel[2])}, float64(texel[3])/255
	} else if f.mode == paintBlend {
		alpha = .62
	}
	light := t.params.Brightness
	axis := side / 2
	if f.dimming {
		light *= [6]float64{t.params.Side, t.params.Side, .5, 1, t.params.Front, t.params.Front}[side]
	}
	if smooth {
		front := cell
		front[axis] += 2*(side&1) - 1
		shadow, level := t.corners(front, p, axis, float64(f.occlusion))
		light *= shadow * level
	} else {
		light *= t.light.at(cell[0], cell[1], cell[2])
	}
	for k := range 3 {
		color[k] *= float64(f.color[k]) * light
	}
	if f.mode == paintBlend {
		if alpha > 0 {
			t.pieces = append(t.pieces, tracePiece{idx: idx, depth: depth, color: color, alpha: alpha})
		}
		return false
	}
	*out = surface{depth, color, true}
	return true
}

// corners blends the contact shadow and the light over a full side from the
// nine open or filled cells before it. front is the one in the middle.
func (t *tracer) corners(front [3]int, p vec, axis int, exponent float64) (shadow, light float64) {
	u, v := (axis+1)%3, (axis+2)%3
	var solid, dark [3][3]bool
	var bright [3][3]float64
	same := true
	for i := range 3 {
		for j := range 3 {
			c := front
			c[u] += i - 1
			c[v] += j - 1
			m := t.models[t.s.block(c[0], c[1], c[2])]
			solid[i][j], dark[i][j] = m.full, m.full && m.filter >= 15
			bright[i][j] = t.light.at(c[0], c[1], c[2])
			same = same && (dark[i][j] || bright[i][j] == bright[1][1])
		}
	}
	corner := func(i, j int) (float64, float64) {
		n := 3 - boolInt(solid[i][1]) - boolInt(solid[1][j]) - boolInt(solid[i][j])
		if solid[i][1] && solid[1][j] {
			n = 0
		}
		sum, count := bright[1][1], 1.0
		add := func(i, j int) {
			if !dark[i][j] {
				sum, count = sum+bright[i][j], count+1
			}
		}
		if !same {
			add(i, 1)
			add(1, j)
			if !dark[i][1] || !dark[1][j] {
				add(i, j)
			}
		}
		return occlusionLight[n], sum / count
	}
	fu, fv := max(0, min(1, float64(p[u]))), max(0, min(1, float64(p[v])))
	for _, c := range [4]struct {
		i, j  int
		share float64
	}{{0, 0, (1 - fu) * (1 - fv)}, {2, 0, fu * (1 - fv)}, {0, 2, (1 - fu) * fv}, {2, 2, fu * fv}} {
		s, l := corner(c.i, c.j)
		shadow, light = shadow+s*c.share, light+l*c.share
	}
	if exponent != 1 {
		shadow = math.Pow(shadow, exponent)
	}
	return shadow, light
}

// terrain draws the sky and the blocks.
func (s *session) drawTerrain(f *frame, light *lighting, params tuning) {
	if biome, _ := s.biomeHere(); biome != s.tintedFor {
		// Grass, leaves and water take their colour from the biome.
		s.models, s.tintedFor = nil, biome
	}
	base := s.newTracer(light, params, f.cam.focal)
	pieces := make([][]tracePiece, f.h)
	rows(f.h, func(y int) {
		t := base
		for x := range f.w {
			idx := y*f.w + x
			ray := f.cam.ray(float32(x), float32(y))
			hit := t.trace(f.cam.eye, ray, idx)
			back := f.sky.at(ray)
			f.depth[idx] = viewDistance
			if hit.hit {
				f.depth[idx] = hit.t
				back = mixRGB(hit.color, back, f.sky.fog.amount(float64(hit.t)))
			} else {
				back = f.sky.celestial(ray, back)
			}
			p := f.im.Pix[4*idx:]
			p[0], p[1], p[2], p[3] = channel(back[0]), channel(back[1]), channel(back[2]), 255
		}
		pieces[y] = t.pieces
	})
	for _, list := range pieces {
		for _, p := range list {
			f.blend(p.idx, p.depth, p.color, p.alpha, p.add)
		}
	}
	s.drawBlockQuads(f, light, params)
}

// drawBlockQuads draws the blocks with a geometry, which may be larger than
// their cell.
func (s *session) drawBlockQuads(f *frame, light *lighting, params tuning) {
	for _, at := range s.modelCells(f.cam.eye) {
		m := s.models[at.id]
		origin := vec{float32(at.x), float32(at.y), float32(at.z)}
		level := light.at(at.x, at.y, at.z)
		if m.filter > 0 {
			// A block that keeps light out is lit from around it.
			for side := range 6 {
				c := [3]int{at.x, at.y, at.z}
				c[side/2] += 2*(side&1) - 1
				level = max(level, light.at(c[0], c[1], c[2]))
			}
		}
		if m.emission > 0 {
			level = max(level, brightness[min(15, m.emission)])
		}
		for i := range m.quads {
			q := &m.quads[i]
			if q.face.hidden {
				continue
			}
			a := origin.Add(q.corner)
			facing := q.normal.Dot(f.cam.eye.Sub(a))
			if facing <= 0 && !q.double {
				continue
			}
			shade := params.Brightness * level
			if q.face.dimming {
				n := q.normal
				down := 1.0
				if n[1] < 0 {
					down = .5
				}
				shade *= float64(n[0]*n[0])*params.Side + float64(n[1]*n[1])*down + float64(n[2]*n[2])*params.Front
			}
			p := paint{mode: q.face.mode, color: [4]float64{float64(q.face.color[0]) * shade, float64(q.face.color[1]) * shade, float64(q.face.color[2]) * shade, 1}}
			uv := q.uv
			if q.face.tex != nil {
				p.tex = q.face.tex.levels[0]
				w, h := float32(p.tex.Rect.Dx()), float32(p.tex.Rect.Dy())
				for k := range uv {
					uv[k][0], uv[k][1] = uv[k][0]*w, uv[k][1]*h
				}
			}
			f.quad([4]vec{a, a.Add(q.u), a.Add(q.u).Add(q.v), a.Add(q.v)}, uv, p)
		}
	}
}

type modelCell struct {
	x, y, z int
	id      uint16
}

const maxModelCells = 1 << 15

// modelCells finds the blocks with quads near the camera. The places within a
// section are kept until the world changes.
func (s *session) modelCells(eye vec) []modelCell {
	any := false
	for _, m := range s.models {
		any = any || m != nil && len(m.quads) > 0
	}
	if !any {
		return nil
	}
	if s.cells == nil || s.cellsAt != s.version || s.cellStates != len(s.names) {
		s.cells, s.cellsAt, s.cellStates = map[[3]int32][]modelCell{}, s.version, len(s.names)
	}
	var out []modelCell
	reach := int32(viewDistance>>4 + 1)
	cx, cz := int32(floor(eye[0])>>4), int32(floor(eye[2])>>4)
	for x := cx - reach; x <= cx+reach; x++ {
		for z := cz - reach; z <= cz+reach; z++ {
			col := s.columns[protocol.ChunkPos{x, z}]
			if col == nil {
				continue
			}
			for k, sub := range col.sub {
				if sub == nil {
					continue
				}
				key := [3]int32{x, int32(k), z}
				list, known := s.cells[key]
				if !known {
					for i, id := range sub {
						if id != 0 && len(s.models[id].quads) > 0 {
							list = append(list, modelCell{int(x)<<4 | i>>8, k*16 + worldBottom + i&15, int(z)<<4 | i>>4&15, id})
						}
					}
					s.cells[key] = list
				}
				if len(out)+len(list) > maxModelCells {
					s.problem("more than %d blocks with a model in view", maxModelCells)
					return out
				}
				out = append(out, list...)
			}
		}
	}
	return out
}
