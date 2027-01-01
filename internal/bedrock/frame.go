package bedrock

import (
	"image"
	"math"
	"runtime"
	"sync"
)

// A frame being drawn: the colours, the depth of what is opaque, who owns each
// pixel, and the see-through pieces, which are mixed in at the end from far to
// near whatever drew them.
type frame struct {
	im    *image.RGBA
	depth []float32
	mask  []uint32
	cam   camera
	w, h  int
	heads []int32
	frags []fragment
	sky   *skyLook
}

type fragment struct {
	next  int32
	depth float32
	color [3]uint8
	alpha uint8
	add   bool
}

// Beyond this many pieces the rest is mixed in at once, out of order.
const maxFragments = 6 << 20

func newFrame(w, h int, cam camera, sky *skyLook) *frame {
	f := &frame{im: image.NewRGBA(image.Rect(0, 0, w, h)), depth: make([]float32, w*h), mask: make([]uint32, w*h), cam: cam, w: w, h: h,
		heads: make([]int32, w*h), sky: sky}
	for i := range f.heads {
		f.heads[i] = -1
	}
	return f
}

// blend adds a see-through piece to a pixel.
func (f *frame) blend(idx int, z float32, color [3]float64, alpha float64, add bool) {
	if alpha <= 0 || z >= f.depth[idx] {
		return
	}
	color = f.fogged(idx, color, z, add)
	alpha = min(1, alpha)
	if len(f.frags) >= maxFragments {
		mix(f.im.Pix[4*idx:], [3]uint8{channel(color[0]), channel(color[1]), channel(color[2])}, alpha, add)
		return
	}
	f.frags = append(f.frags, fragment{f.heads[idx], z, [3]uint8{channel(color[0]), channel(color[1]), channel(color[2])}, uint8(alpha*255 + .5), add})
	f.heads[idx] = int32(len(f.frags) - 1)
}

func mix(pix []uint8, color [3]uint8, alpha float64, add bool) {
	for k := range 3 {
		if add {
			pix[k] = channel(float64(pix[k]) + float64(color[k])*alpha)
		} else {
			pix[k] = channel(float64(pix[k])*(1-alpha) + float64(color[k])*alpha + .5)
		}
	}
}

// write sets an opaque pixel.
func (f *frame) write(idx int, z float32, color [3]float64, owner uint32) {
	f.depth[idx] = z
	f.mask[idx] = owner
	color = f.fogged(idx, color, z, false)
	p := f.im.Pix[4*idx:]
	p[0], p[1], p[2], p[3] = channel(color[0]), channel(color[1]), channel(color[2]), 255
}

func (f *frame) fogged(idx int, color [3]float64, z float32, add bool) [3]float64 {
	if f.sky == nil {
		return color
	}
	amount := f.sky.fog.amount(float64(z))
	if amount <= 0 {
		return color
	}
	// What adds light fades in the fog instead of turning into it.
	var behind [3]float64
	if !add {
		x, y := idx%f.w, idx/f.w
		behind = f.sky.at(f.cam.ray(float32(x), float32(y)))
	}
	for k := range 3 {
		color[k] += (behind[k] - color[k]) * amount
	}
	return color
}

// rows runs a function for every row, spread over the processors.
func rows(h int, each func(y int)) {
	workers := min(12, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for worker := range workers {
		wg.Go(func() {
			for y := worker; y < h; y += workers {
				each(y)
			}
		})
	}
	wg.Wait()
}

// composite mixes the see-through pieces in, farthest first.
func (f *frame) composite() {
	if len(f.frags) == 0 {
		return
	}
	rows(f.h, func(y int) {
		var list []fragment
		for x := range f.w {
			idx := y*f.w + x
			if f.heads[idx] < 0 {
				continue
			}
			list = list[:0]
			for at := f.heads[idx]; at >= 0; at = f.frags[at].next {
				if piece := f.frags[at]; piece.depth < f.depth[idx] {
					list = append(list, piece)
				}
			}
			// The list is newest first. Equal depths keep the order they were drawn in.
			for i := 1; i < len(list); i++ {
				for j := i; j > 0 && list[j].depth < list[j-1].depth; j-- {
					list[j], list[j-1] = list[j-1], list[j]
				}
			}
			for i := len(list) - 1; i >= 0; i-- {
				mix(f.im.Pix[4*idx:], list[i].color, float64(list[i].alpha)/255, list[i].add)
			}
			f.heads[idx] = -1
		}
	})
	f.frags = f.frags[:0]
}

// How a textured quad is put on the screen.
type paintMode uint8

const (
	paintOpaque paintMode = iota
	paintCutout
	paintBlend
	paintAdd
	// paintSolid shows every pixel that is not fully clear as opaque.
	paintSolid
)

type paint struct {
	tex   *image.NRGBA
	mode  paintMode
	color [4]float64
	owner uint32
	// through draws over what is in front of it.
	through bool
	// disc fades out from the centre where a texture is missing.
	disc bool
}

var white = [4]float64{1, 1, 1, 1}

type vertex struct {
	x, y, z float32
	u, v    float32
}

func clipNear(in []vertex) []vertex {
	out := make([]vertex, 0, len(in)+2)
	for i := range in {
		a, b := in[i], in[(i+1)%len(in)]
		if a.z >= nearPlane {
			out = append(out, a)
		}
		if (a.z >= nearPlane) != (b.z >= nearPlane) {
			t := (nearPlane - a.z) / (b.z - a.z)
			out = append(out, vertex{a.x + t*(b.x-a.x), a.y + t*(b.y-a.y), nearPlane, a.u + t*(b.u-a.u), a.v + t*(b.v-a.v)})
		}
	}
	return out
}

// quad rasterises with perspective-correct texture coordinates in texels.
func (f *frame) quad(corners [4]vec, uv [4][2]float32, p paint) int {
	w, h := f.w, f.h
	poly := make([]vertex, 4)
	for k := range 4 {
		v := f.cam.view(corners[k])
		poly[k] = vertex{v[0], v[1], v[2], uv[k][0], uv[k][1]}
	}
	poly = clipNear(poly)
	if len(poly) < 3 {
		return 0
	}
	type screenVertex struct{ x, y, iz, uz, vz float32 }
	sv := make([]screenVertex, len(poly))
	for k, p := range poly {
		x, y := f.cam.screen(vec{p.x, p.y, p.z})
		if math.IsNaN(float64(x + y)) {
			return 0
		}
		sv[k] = screenVertex{max(-1e6, min(1e6, x)), max(-1e6, min(1e6, y)), 1 / p.z, p.u / p.z, p.v / p.z}
	}
	var tw, th int
	if p.tex != nil {
		tw, th = p.tex.Rect.Dx(), p.tex.Rect.Dy()
		if tw == 0 || th == 0 {
			return 0
		}
	}
	drawn := 0
	for k := 1; k+1 < len(sv); k++ {
		a, b, c := sv[0], sv[k], sv[k+1]
		area := (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x)
		if area == 0 {
			continue
		}
		minX := max(0, int(math.Floor(float64(min(a.x, b.x, c.x)))))
		maxX := min(w-1, int(math.Ceil(float64(max(a.x, b.x, c.x)))))
		minY := max(0, int(math.Floor(float64(min(a.y, b.y, c.y)))))
		maxY := min(h-1, int(math.Ceil(float64(max(a.y, b.y, c.y)))))
		// The second half of a quad leaves the shared edge to the first, so
		// that see-through quads do not mix twice along it.
		shared := k > 1
		for y := minY; y <= maxY; y++ {
			py := float32(y)
			for x := minX; x <= maxX; x++ {
				px := float32(x)
				w0 := ((b.x-px)*(c.y-py) - (b.y-py)*(c.x-px)) / area
				w1 := ((c.x-px)*(a.y-py) - (c.y-py)*(a.x-px)) / area
				w2 := 1 - w0 - w1
				if w0 < 0 || w1 < 0 || w2 < 0 || shared && w2 == 0 {
					continue
				}
				z := 1 / (w0*a.iz + w1*b.iz + w2*c.iz)
				idx := y*w + x
				if z >= f.depth[idx] && !p.through {
					continue
				}
				u := (w0*a.uz + w1*b.uz + w2*c.uz) * z
				v := (w0*a.vz + w1*b.vz + w2*c.vz) * z
				texel := [4]uint8{255, 255, 255, 255}
				if p.tex != nil {
					tx := min(tw-1, max(0, int(math.Floor(float64(u)))))
					ty := min(th-1, max(0, int(math.Floor(float64(v)))))
					copy(texel[:], p.tex.Pix[p.tex.PixOffset(p.tex.Rect.Min.X+tx, p.tex.Rect.Min.Y+ty):])
				} else if p.disc {
					dx, dy := 2*u-1, 2*v-1
					texel[3] = channel(255 * (2 - 2*float64(dx*dx+dy*dy)))
				}
				if f.put(idx, z, texel, p) {
					drawn++
				}
			}
		}
	}
	return drawn
}

func (f *frame) put(idx int, z float32, texel [4]uint8, p paint) bool {
	color := [3]float64{float64(texel[0]) * p.color[0], float64(texel[1]) * p.color[1], float64(texel[2]) * p.color[2]}
	switch p.mode {
	case paintCutout:
		if texel[3] < 128 {
			return false
		}
	case paintSolid:
		if texel[3] == 0 {
			return false
		}
	case paintBlend, paintAdd:
		alpha := float64(texel[3]) / 255 * p.color[3]
		if alpha <= 0 {
			return false
		}
		if p.through {
			mix(f.im.Pix[4*idx:], [3]uint8{channel(color[0]), channel(color[1]), channel(color[2])}, alpha, p.mode == paintAdd)
		} else {
			f.blend(idx, z, color, alpha, p.mode == paintAdd)
		}
		if p.owner != 0 && texel[3] >= 128 {
			f.mask[idx] = p.owner
		}
		return true
	}
	if p.through {
		pix := f.im.Pix[4*idx:]
		pix[0], pix[1], pix[2] = channel(color[0]), channel(color[1]), channel(color[2])
		return true
	}
	f.write(idx, z, color, p.owner)
	return true
}

// model draws the quads of a posed model. Its light is in the shade of each quad.
func (f *frame) model(owner uint32, m posedModel) int {
	drawn := 0
	for i := range m.quads {
		q := &m.quads[i]
		if m.textures[q.texture] == nil {
			continue
		}
		shade := float64(q.shade)
		p := paint{tex: m.textures[q.texture], color: [4]float64{shade, shade, shade, 1}, owner: owner}
		switch {
		case q.blend:
			p.mode = paintBlend
		case q.cutout:
			p.mode = paintCutout
		}
		if q.color != ([4]float32{}) {
			for k := range 4 {
				p.color[k] *= float64(q.color[k])
			}
		}
		drawn += f.quad(q.corners, q.uv, p)
	}
	return drawn
}

// ray is the direction through a pixel, one block deep along the view axis.
func (c *camera) ray(x, y float32) vec {
	return c.forward.Add(c.up.Mul(((c.height-1)/2 - y) / c.focal)).Add(c.right.Mul((x - (c.width-1)/2) / c.focal))
}

// line draws a segment as a thin strip that keeps its width on the screen.
func (f *frame) line(a, b vec, width float64, p paint) {
	va, vb := f.cam.view(a), f.cam.view(b)
	if va[2] < nearPlane && vb[2] < nearPlane {
		return
	}
	if va[2] < nearPlane {
		va = vb.Add(va.Sub(vb).Mul((vb[2] - nearPlane) / (vb[2] - va[2])))
	} else if vb[2] < nearPlane {
		vb = va.Add(vb.Sub(va).Mul((va[2] - nearPlane) / (va[2] - vb[2])))
	}
	x0, y0 := f.cam.screen(va)
	x1, y1 := f.cam.screen(vb)
	steps := int(max(math.Abs(float64(x1-x0)), math.Abs(float64(y1-y0)))) + 1
	if steps > 1<<14 {
		// Only the part on the screen is walked.
		t0, t1, ok := clipSegment(x0, y0, x1, y1, float32(f.w), float32(f.h))
		if !ok {
			return
		}
		ia, ib := 1/va[2], 1/vb[2]
		za, zb := 1/(ia+(ib-ia)*t0), 1/(ia+(ib-ia)*t1)
		x0, y0, x1, y1 = x0+(x1-x0)*t0, y0+(y1-y0)*t0, x0+(x1-x0)*t1, y0+(y1-y0)*t1
		va[2], vb[2] = za, zb
		steps = int(max(math.Abs(float64(x1-x0)), math.Abs(float64(y1-y0)))) + 1
	}
	half := int(max(0, math.Round((width-1)/2)))
	seen := -1
	for i := 0; i <= steps; i++ {
		t := float32(i) / float32(steps)
		z := 1 / (1/va[2] + (1/vb[2]-1/va[2])*t)
		cx, cy := int(math.Round(float64(x0+(x1-x0)*t))), int(math.Round(float64(y0+(y1-y0)*t)))
		if at := cy*f.w*4 + cx; at == seen {
			continue
		} else {
			seen = at
		}
		for y := cy - half; y <= cy+half; y++ {
			for x := cx - half; x <= cx+half; x++ {
				if x < 0 || y < 0 || x >= f.w || y >= f.h {
					continue
				}
				if idx := y*f.w + x; p.through || z < f.depth[idx]+.01 {
					f.put(idx, z, [4]uint8{255, 255, 255, 255}, p)
				}
			}
		}
	}
}

func clipSegment(x0, y0, x1, y1, w, h float32) (float32, float32, bool) {
	t0, t1 := float32(0), float32(1)
	for _, e := range [4][2]float32{{x0 - x1, x0 + 2}, {x1 - x0, w + 2 - x0}, {y0 - y1, y0 + 2}, {y1 - y0, h + 2 - y0}} {
		p, q := e[0], e[1]
		if p == 0 {
			if q < 0 {
				return 0, 0, false
			}
			continue
		}
		if r := q / p; p < 0 {
			t0 = max(t0, r)
		} else {
			t1 = min(t1, r)
		}
	}
	return t0, t1, t0 < t1
}
