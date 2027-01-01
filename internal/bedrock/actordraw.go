package bedrock

import (
	"math"
	"math/rand/v2"
	"strings"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

func containsFold(text, part string) bool { return strings.Contains(strings.ToLower(text), part) }

// drawActors draws every entity: with its pack's model, as a person, an item or
// a painting, or as its collision box when nothing says how it looks.
func (s *session) drawActors(f *frame, light *lighting, params tuning, ids []uint64) {
	for i, id := range ids {
		a := s.actors[id]
		owner := uint32(i + 1)
		at := s.feetOf(a)
		level := light.near(at.Add(vec{0, min(1, a.Height/2), 0}))
		if a.Kind == "minecraft:painting" {
			level = light.near(at.Add(paintingFront(a.direction).Mul(.5)))
		}
		if a.landed || a.flag(protocol.EntityDataFlagInvisible) && !a.flag(protocol.EntityDataFlagRenderWhenInvisible) {
			if a.flag(protocol.EntityDataFlagInvisible) && a.Kind == "minecraft:player" {
				s.drawWornOnly(f, a, owner, params, level)
			}
			continue
		}
		switch {
		case a.posed != nil && a.animator.entity != playerEntity:
			f.model(owner, blockLit(s.dressed(a), params, level))
			if a.onFire() {
				s.drawFire(f, a, owner)
			}
		case a.Kind == "minecraft:player" && s.assets != nil:
			f.model(owner, blockLit(s.person(a), params, level))
			if a.onFire() {
				s.drawFire(f, a, owner)
			}
		case a.Kind == "minecraft:item" && a.stack.Count > 0:
			s.drawDropped(f, a, owner, params, level)
		case a.Kind == "minecraft:painting":
			s.drawPainting(f, a, owner, level)
		default:
			a.drawBounds(f, owner)
			if a.onFire() {
				s.drawFire(f, a, owner)
			}
		}
	}
	for _, id := range ids {
		s.drawNameTag(f, s.actors[id])
	}
}

// dressed is the model of an entity with what it holds and wears.
func (s *session) dressed(a *actor) posedModel {
	m := *a.posed
	m.quads = append([]quad(nil), m.quads...)
	if h := a.animator.holder(); h != nil {
		size := a.animator.pose[0].scale
		world := entityMatrix(s.feetOf(a), float64(a.shownYaw), a.scale()).Mul4(mgl64.Scale3D(size[0], size[1], size[2]))
		m.join(s.wornModels(a, world, h, nil)...)
	}
	return m
}

func (a *actor) onFire() bool { return a.flag(protocol.EntityDataFlagOnFire) }

// drawWornOnly draws what an invisible player still shows.
func (s *session) drawWornOnly(f *frame, a *actor, owner uint32, params tuning, level float64) {
	if s.assets == nil {
		return
	}
	g := s.looks(a).model()
	p := s.poseOf(a)
	pose := humanPose(g, p)
	world := s.personMatrix(a, p)
	m := posedModel{}
	m.join(s.wornModels(a, world, holderOf(g, pose), nil)...)
	s.armour(a, &m, g, pose, world)
	f.model(owner, blockLit(m, params, level))
}

// holder is the skeleton of a modelled entity.
func (m *animator) holder() *holder {
	if len(m.pose) == 0 {
		return nil
	}
	return holderOf(m.pose[0].geometry, m.pose[0].pose)
}

// drawDropped draws an item on the ground, which bobs and turns.
func (s *session) drawDropped(f *frame, a *actor, owner uint32, params tuning, level float64) {
	t := float64(s.tick-min(s.tick, a.born)) * tickSeconds
	at := s.feetOf(a)
	bob := math.Sin(t*2+float64(a.ID%628)/100)*.05 + .25
	world := mgl64.Translate3D(float64(at[0]), float64(at[1])+bob, float64(at[2])).Mul4(mgl64.HomogRotate3DY(t))
	scale := .5 / 16
	if _, block := s.blockOfItem(a.stack); block {
		scale = .25 / 16
	}
	copies := 1
	for _, n := range []uint16{2, 17, 33, 49} {
		copies += boolInt(a.stack.Count >= n)
	}
	for i := range copies {
		shift := mgl64.Translate3D(float64(i)*2.2, float64(i)*1.4, float64(i)*2.6)
		if m, ok := s.itemModel(a.stack, world.Mul4(mgl64.Scale3D(scale, scale, scale)).Mul4(shift), false); ok {
			f.model(owner, blockLit(m, params, level))
		}
	}
}

// drawFire draws flames around a burning entity.
func (s *session) drawFire(f *frame, a *actor, owner uint32) {
	at := s.feetOf(a)
	w, h := max(.3, a.Width), max(.5, a.Height)
	toEye := f.cam.eye.Sub(at)
	if toEye[1] = 0; toEye.Len() > 1e-3 {
		toEye = toEye.Normalize()
	}
	for i := range 3 {
		up := float32(i) * h * .33
		flicker := float32(.85 + .15*math.Sin(float64(s.tick)*.9+float64(i)*2))
		side := f.cam.right.Mul(w * .7 * flicker)
		base := at.Add(vec{0, up, 0}).Add(toEye.Mul(w * .5))
		top := base.Add(vec{0, h * .5 * flicker, 0})
		f.quad([4]vec{top.Sub(side), top.Add(side), base.Add(side), base.Sub(side)}, [4][2]float32{{0, 0}, {16, 0}, {16, 16}, {0, 16}},
			paint{tex: flamePicture, mode: paintBlend, color: [4]float64{1, 1, 1, .9}})
	}
}

// flamePicture is a small fire drawn from a formula.
var flamePicture = func() *imageNRGBA {
	im := newPicture(16, 16)
	for y := range 16 {
		for x := range 16 {
			dx := (float64(x) - 7.5) / 7.5
			rise := 1 - float64(y)/15
			edge := .9 - rise*.8 + .22*math.Sin(float64(x)*1.9+rise*3)
			heat := edge - math.Abs(dx)*.75 - rise*.25
			if heat <= 0 {
				continue
			}
			o := im.PixOffset(x, y)
			im.Pix[o], im.Pix[o+1], im.Pix[o+2], im.Pix[o+3] = 255, channel(90+heat*260), channel(heat*120), channel(120+heat*400)
		}
	}
	return im
}()

// Models take the same per-axis face light as blocks, and the light of their place.
func blockLit(m posedModel, params tuning, level float64) posedModel {
	m.quads = append([]quad(nil), m.quads...)
	for i, q := range m.quads {
		light := level
		if q.bright {
			light = 1
		}
		if n := q.normal; n != (vec{}) {
			light *= (float64(n[0]*n[0])*params.Side + float64(n[1]*n[1]) + float64(n[2]*n[2])*params.Front) * params.Brightness
			m.quads[i].shade = float32(light)
		} else {
			m.quads[i].shade *= float32(light)
		}
	}
	return m
}

// Show the server collision volume as a diagnostic box. The same depth
// buffer handles terrain occlusion and particles passing behind the actor.
func (a *actor) drawBounds(f *frame, owner uint32) {
	if a.Width <= 0 || a.Height <= 0 {
		return
	}
	cam := &f.cam
	half := a.Width / 2
	at := a.Position
	if a.placed {
		at = a.shown
	}
	lo := at.Sub(cam.eye).Sub(vec{half, 0, half})
	hi := lo.Add(vec{a.Width, a.Height, a.Width})
	left, top, endX, endY := f.w, f.h, 0, 0
	// Bound the work by projecting all eight corners. For boxes crossing the
	// near plane the projection is unbounded, so use the screen as the limit.
	for i := range 8 {
		corner := lo
		for k := range 3 {
			if i&(1<<k) != 0 {
				corner[k] = hi[k]
			}
		}
		z := corner.Dot(cam.forward)
		if z <= .01 {
			if lo.Add(hi).Dot(cam.forward) < -2*(a.Width+a.Height) {
				return
			}
			left, top, endX, endY = 0, 0, f.w, f.h
			break
		}
		x := int(float32(f.w)/2 + corner.Dot(cam.right)*cam.focal/z)
		y := int(float32(f.h)/2 - corner.Dot(cam.up)*cam.focal/z)
		left, top = min(left, x), min(top, y)
		endX, endY = max(endX, x+1), max(endY, y+1)
	}
	for y := max(0, top); y < min(f.h, endY); y++ {
		for x := max(0, left); x < min(f.w, endX); x++ {
			ray := cam.ray(float32(x), float32(y))
			idx := y*f.w + x
			near, far, side := hitBox([3]float32(lo), [3]float32(hi), vec{}, ray)
			if near <= .01 || near >= min(far, f.depth[idx]) {
				continue
			}
			c := [3]byte{164, 255, 210}[side/2]
			f.depth[idx], f.mask[idx] = near, owner
			pixel := f.im.Pix[4*idx:]
			pixel[0], pixel[1], pixel[2] = c/4, c, c
			if a.Kind == "minecraft:player" {
				pixel[0], pixel[1], pixel[2] = c, c-c/4, c/4
			}
		}
	}
}

// particleLook is how a particle looks at a moment.
type particleLook struct {
	size     [2]float64
	color    [4]float64
	uv, span [2]float64
}

func (e *emitter) appearance(s *session, x *particle) particleLook {
	p := e.program
	b := p.billboard
	sc := x.scope(s, e)
	sc.rng = rand.New(rand.NewPCG(x.seed, s.tick))
	out := particleLook{size: [2]float64{.1, .1}, color: p.tint.color(sc), span: [2]float64{1, 1}}
	scale := [2]float64{b.width, b.height}
	for i := range 2 {
		out.size[i] = max(-64, min(64, orNumber(b.size[i], sc, .1)))
		out.uv[i] = orNumber(b.uv[i], sc, 0) / scale[i]
		out.span[i] = orNumber(b.span[i], sc, scale[i]) / scale[i]
	}
	if f := b.flip; f != nil {
		frames := max(1, math.Floor(orNumber(f.frames, sc, 1)))
		at := math.Floor(x.age * f.fps)
		if f.stretch && x.life > 0 && !math.IsInf(x.life, 0) {
			at = math.Floor(x.age / x.life * frames)
		}
		if f.loop {
			at = math.Mod(at, frames)
		}
		at = max(0, min(frames-1, at))
		for i := range 2 {
			out.uv[i] += at * f.step[i] / scale[i]
			out.span[i] = f.size[i] / scale[i]
		}
	}
	return out
}

// axes are the directions of a billboard's width and height.
func (e *emitter) axes(s *session, x *particle, cam *camera) (right, up vec) {
	b := e.program.billboard
	world := vec{0, 1, 0}
	toCamera := cam.eye.Sub(x.position)
	if toCamera.Len() < 1e-6 {
		toCamera = cam.forward.Mul(-1)
	}
	face := func(normal, up vec) (vec, vec) {
		r := up.Cross(normal)
		if r.Len() < 1e-5 {
			r = cam.right
		}
		r = r.Normalize()
		return r, normal.Cross(r).Normalize()
	}
	heading := vec{1, 0, 0}
	if strings.HasPrefix(b.facing, "direction_") || b.facing == "lookat_direction" {
		d := x.heading
		if b.direction != nil {
			d = evalTriple(*b.direction, x.scope(s, e))
		}
		v := vec{float32(d[0]), float32(d[1]), float32(d[2])}
		if l := float64(v.Len()); l > 1e-9 && (b.direction != nil || l >= b.threshold) {
			heading = v.Mul(float32(1 / l))
		}
	}
	switch b.facing {
	case "rotate_y":
		r := vec{cam.right[0], 0, cam.right[2]}
		if r.Len() < 1e-5 {
			return cam.right, world
		}
		return r.Normalize(), world
	case "lookat_xyz":
		return face(toCamera.Normalize(), world)
	case "lookat_y":
		flat := vec{toCamera[0], 0, toCamera[2]}
		if flat.Len() < 1e-5 {
			flat = cam.forward.Mul(-1)
			flat[1] = 0
		}
		if flat.Len() < 1e-5 {
			return cam.right, world
		}
		r, _ := face(flat.Normalize(), world)
		return r, world
	case "lookat_direction":
		// The width lies along the heading, and the face turns to the camera.
		u := toCamera.Cross(heading)
		if u.Len() < 1e-5 {
			u = cam.up
		}
		return heading, u.Normalize()
	case "direction_x":
		_, u := face(heading, world)
		return heading, u
	case "direction_y":
		// Here it is the width that aims upwards.
		r := world.Sub(heading.Mul(heading[1]))
		if r.Len() < 1e-3 {
			r = vec{1, 0, 0}
		}
		return r.Normalize(), heading
	case "direction_z":
		return face(heading, world)
	case "emitter_transform_xy", "emitter_transform_xz", "emitter_transform_yz":
		x, y, z := vec{1, 0, 0}, vec{0, 1, 0}, vec{0, 0, 1}
		if e.turned {
			to := func(v vec) vec {
				t := turn(e.turn, [3]float64{float64(v[0]), float64(v[1]), float64(v[2])})
				return vec{float32(t[0]), float32(t[1]), float32(t[2])}
			}
			x, y, z = to(x), to(y), to(z)
		}
		switch b.facing {
		case "emitter_transform_xy":
			return x, y
		case "emitter_transform_xz":
			return x, z
		}
		return z, y
	}
	return cam.right, cam.up
}

func (s *session) effectTexture(path string) *imageNRGBA {
	if name, own := strings.CutPrefix(path, spritePrefix); own {
		return sprites()[name]
	}
	if s.assets == nil || path == "" {
		return nil
	}
	im, err := s.assets.texture(path)
	if err != nil {
		s.problem("particle %v, drawn as a soft disc", err)
		return nil
	}
	return im
}

func (s *session) drawParticles(f *frame, light *lighting, params tuning) {
	for _, e := range s.active {
		p := e.program
		tex := s.effectTexture(p.texture)
		mode := paintBlend
		switch p.material {
		case "particles_add":
			mode = paintAdd
		case "particles_alpha":
			mode = paintSolid
		case "particles_opaque":
			mode = paintOpaque
		}
		if tex == nil && mode != paintAdd {
			mode = paintBlend
		}
		for _, x := range e.particles {
			if x.position.Sub(f.cam.eye).Dot(f.cam.forward) <= nearPlane {
				continue
			}
			look := e.appearance(s, x)
			right, up := e.axes(s, x, &f.cam)
			if x.rotation != 0 {
				sin, cos := math.Sincos(x.rotation * math.Pi / 180)
				right, up = right.Mul(float32(cos)).Add(up.Mul(float32(sin))), up.Mul(float32(cos)).Sub(right.Mul(float32(sin)))
			}
			// The size of the format is from the middle to the edge.
			r, u := right.Mul(float32(look.size[0]*params.ParticleSize)), up.Mul(float32(look.size[1]*params.ParticleSize))
			at := x.position
			corners := [4]vec{at.Sub(r).Add(u), at.Add(r).Add(u), at.Add(r).Sub(u), at.Sub(r).Sub(u)}
			c := look.color
			if p.lit {
				level := light.near(at)
				for k := range 3 {
					c[k] *= level
				}
			}
			ink := paint{tex: tex, mode: mode, color: c}
			uv := [4][2]float32{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
			if tex == nil {
				ink.disc = true
			} else {
				w, h := float64(tex.Rect.Dx()), float64(tex.Rect.Dy())
				u0, v0 := float32(look.uv[0]*w), float32(look.uv[1]*h)
				u1, v1 := float32((look.uv[0]+look.span[0])*w), float32((look.uv[1]+look.span[1])*h)
				uv = [4][2]float32{{u0, v0}, {u1, v0}, {u1, v1}, {u0, v1}}
			}
			f.quad(corners, uv, ink)
		}
	}
}
