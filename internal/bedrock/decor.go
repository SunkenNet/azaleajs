package bedrock

import (
	"image"
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

type imageNRGBA = image.NRGBA

func newPicture(w, h int) *imageNRGBA { return image.NewNRGBA(image.Rect(0, 0, w, h)) }

// What block entities add to a block: the text of signs, the item in a frame,
// the patterns of a banner, the face of a head. Drawn simply.

var dyeColors = [16]uint32{0x1d1d21, 0xb02e26, 0x5e7c16, 0x835432, 0x3c44aa, 0x8932b8, 0x169c9c, 0x9d9d97, 0x474f52, 0xf38baa, 0x80c71f, 0xfed83d, 0x3ab3da, 0xc74ebd, 0xf9801d, 0xf9fffe}

const decorReach = 48

func (s *session) drawBlockEntities(f *frame, light *lighting, params tuning) {
	for _, row := range s.nearBlockEntities("", decorReach, 2048) {
		at := row.pos
		id := s.block(int(at[0]), int(at[1]), int(at[2]))
		if id == 0 {
			continue
		}
		state := s.stateOf(id)
		level := light.near(blockCenter(at))
		switch kind := nbtString(row.data["id"]); kind {
		case "Sign", "HangingSign":
			s.drawSign(f, at, state, row.data, level)
		case "ItemFrame", "GlowItemFrame":
			s.drawFrameItem(f, at, state, row.data, params, level)
		case "Banner":
			s.drawBanner(f, at, state, row.data, level)
		case "Skull":
			s.drawHead(f, at, state, row.data, params, level)
		}
	}
}

// standing gives the direction that a block faces, as a yaw. Blocks on the
// ground turn in sixteenths, blocks on a wall by sides.
func standing(name string, props map[string]any) (yaw float64, wall bool) {
	round := !strings.Contains(name, "wall")
	if strings.Contains(name, "hanging") {
		round = nbtBool(props["hanging"], false) && nbtBool(props["attached_bit"], false)
	}
	if v, ok := props["ground_sign_direction"]; ok && round {
		return float64(nbtInt(v, 0)) * 22.5, false
	}
	switch facing(props) {
	case "south":
		return 0, true
	case "west":
		return 90, true
	case "north":
		return 180, true
	case "east":
		return 270, true
	}
	return 0, false
}

func planeAxes(yaw float64) (out, right vec) {
	d := direction(float32(yaw), 0)
	return d, vec{0, 1, 0}.Cross(d)
}

var woodColors = []struct {
	part  string
	color uint32
}{{"dark_oak", 0x4a3018}, {"darkoak", 0x4a3018}, {"pale_oak", 0xe3d9d2}, {"spruce", 0x775833}, {"birch", 0xc8b77a}, {"jungle", 0xa6754e}, {"acacia", 0xad5d32},
	{"mangrove", 0x77342f}, {"cherry", 0xe2b3ac}, {"bamboo", 0xc9b350}, {"crimson", 0x6e3049}, {"warped", 0x2d6f6b}}

func woodColor(name string) uint32 {
	for _, c := range woodColors {
		if strings.Contains(name, c.part) {
			return c.color
		}
	}
	return 0xa8834e
}

// Where the middle of a sign's board is over the middle of its block, and how
// far it stands out from there.
func signPlace(name string, wall bool) (height, out float64) {
	switch {
	case strings.Contains(name, "hanging"):
		return -3. / 16, 0
	case wall:
		return .0208, -.4375
	}
	return 1. / 3, 0
}

const signDepth = .0417

// decorQuads are the wooden parts of signs and banners, which stand in sixteen
// directions. Nil for other blocks.
func decorQuads(name string, props map[string]any) []drawQuad {
	sign, banner := strings.HasSuffix(name, "_sign"), strings.HasSuffix(name, "_banner")
	if !sign && !banner {
		return nil
	}
	yaw, wall := standing(name, props)
	turn := mgl64.HomogRotate3DY(-yaw * math.Pi / 180)
	var out []drawQuad
	part := func(lo, hi mgl64.Vec3, color uint32) {
		f := facePaint{color: rgb(color), dimming: true}
		for side := range 6 {
			c := sideCorners(side)
			for k := range c {
				for axis := range 3 {
					c[k][axis] = lo[axis] + c[k][axis]*(hi[axis]-lo[axis]) + .5
				}
			}
			out = append(out, transformQuad(c, turn, unitUV, f, false))
		}
	}
	wood := woodColor(name)
	height, back := signPlace(name, wall)
	switch {
	case banner && wall:
		part(mgl64.Vec3{-.4167, .31, -.5}, mgl64.Vec3{.4167, .354, -.455}, woodColor(""))
	case banner:
		part(mgl64.Vec3{-.0417, -.5, -.0417}, mgl64.Vec3{.0417, 1.25, .0417}, woodColor(""))
		part(mgl64.Vec3{-.4167, 1.25, -.0417}, mgl64.Vec3{.4167, 1.3333, .0417}, woodColor(""))
	case strings.Contains(name, "hanging"):
		part(mgl64.Vec3{-.4375, -.5, -.0625}, mgl64.Vec3{.4375, .125, .0625}, wood)
		for _, x := range []float64{-.34, .34} {
			part(mgl64.Vec3{x - .02, .125, -.02}, mgl64.Vec3{x + .02, .5, .02}, 0x50545c)
		}
		if !nbtBool(props["hanging"], false) {
			part(mgl64.Vec3{-.5, .375, -.125}, mgl64.Vec3{.5, .5, .125}, wood)
		}
	default:
		part(mgl64.Vec3{-.5, height - .25, back - signDepth}, mgl64.Vec3{.5, height + .25, back + signDepth}, wood)
		if !wall {
			part(mgl64.Vec3{-.0417, -.5, -.0417}, mgl64.Vec3{.0417, height - .25, .0417}, wood)
		}
	}
	return out
}

func (s *session) drawSign(f *frame, at protocol.BlockPos, state blockState, data map[string]any, level float64) {
	front, back, ok := signTexts(data)
	if !ok {
		return
	}
	yaw, wall := standing(state.name, state.props)
	out, right := planeAxes(yaw)
	height, behind := signPlace(state.name, wall)
	center := blockCenter(at).Add(vec{0, float32(height), 0}).Add(out.Mul(float32(behind)))
	depth := float32(signDepth + .004)
	if strings.Contains(state.name, "hanging") {
		depth = .0665
	}
	side := func(t signText, out, right vec) {
		if t.Text == "" {
			return
		}
		shade := level
		if t.Glow {
			shade = 1
		}
		ink := toRGB(t.Color)
		color := uint32(channel(ink[0]*shade))<<16 | uint32(channel(ink[1]*shade))<<8 | uint32(channel(ink[2]*shade))
		s.drawPlate(f, plate{text: s.readText(t.Text), at: center.Add(out.Mul(depth)), right: right, up: vec{0, 1, 0}, size: 1. / 96, color: color, alpha: 1, gap: 2, backText: true})
	}
	side(front, out, right)
	if !wall || strings.Contains(state.name, "hanging") {
		side(back, out.Mul(-1), right.Mul(-1))
	}
}

// stackOf reads an item stack as worlds store it, by name.
func (s *session) stackOf(v any) (itemStack, bool) {
	m := nbtMap(v)
	name := nbtString(m["Name"])
	if name == "" {
		return itemStack{}, false
	}
	out := itemStack{Count: uint16(max(1, min(64, nbtInt(m["Count"], 1)))), NBTData: nbtMap(m["tag"])}
	for id, known := range s.items {
		if known == name {
			out.NetworkID = id
		}
	}
	if block := nbtMap(m["Block"]); block != nil {
		if raw, ok := s.registered.network(nbtString(block["name"]), nbtMap(block["states"]), s.hashed); ok {
			out.BlockRuntimeID = int32(raw)
		}
	}
	return out, out.NetworkID != 0
}

func (s *session) drawFrameItem(f *frame, at protocol.BlockPos, state blockState, data map[string]any, params tuning, level float64) {
	name := facing(state.props)
	out := map[string]vec{"up": {0, 1, 0}, "down": {0, -1, 0}, "north": {0, 0, -1}, "south": {0, 0, 1}, "west": {-1, 0, 0}, "east": {1, 0, 0}}[name]
	up := vec{0, 1, 0}
	if name == "up" {
		up = vec{0, 0, -1}
	} else if name == "down" {
		up = vec{0, 0, 1}
	}
	right := up.Cross(out)
	center := blockCenter(at).Sub(out.Mul(.47))
	stack, ok := s.stackOf(data["Item"])
	size := float32(.375)
	id, isMap := mapOf(stack)
	if isMap || nbtBool(state.props["item_frame_map_bit"], false) {
		size = .5
	}
	rect := func(half, lift float32) [4]vec {
		c := center.Add(out.Mul(lift))
		r, u := right.Mul(half), up.Mul(half)
		return [4]vec{c.Sub(r).Add(u), c.Add(r).Add(u), c.Add(r).Sub(u), c.Sub(r).Sub(u)}
	}
	f.quad(rect(size, .01), [4][2]float32{}, paint{color: [4]float64{.45 * level, .32 * level, .2 * level, 1}})
	f.quad(rect(size-.06, .02), [4][2]float32{}, paint{color: [4]float64{.66 * level, .52 * level, .36 * level, 1}})
	if !ok {
		return
	}
	shade := level
	if nbtString(data["id"]) == "GlowItemFrame" {
		shade = 1
	}
	if isMap {
		picture := s.screen.maps[id]
		if picture == nil {
			_ = s.askMap(id)
			return
		}
		turns := int(math.Round(nbtFloat(data["ItemRotation"], 0)/90)) & 3
		f.quad(rect(.5, .03), turnUV([4][2]float32{{0, 0}, {mapSide, 0}, {mapSide, mapSide}, {0, mapSide}}, -turns&3), paint{tex: picture.im, mode: paintCutout, color: [4]float64{shade, shade, shade, 1}})
		return
	}
	// The item's own axes: its width, its height and toward the viewer.
	to := func(v vec) mgl64.Vec3 { return mgl64.Vec3{float64(v[0]), float64(v[1]), float64(v[2])} }
	r, u, o := to(right), to(up), to(out)
	c := to(center.Add(out.Mul(.06)))
	world := mgl64.Mat4{r[0], r[1], r[2], 0, u[0], u[1], u[2], 0, o[0], o[1], o[2], 0, c[0], c[1], c[2], 1}
	world = world.Mul4(mgl64.HomogRotate3DZ(-nbtFloat(data["ItemRotation"], 0) * math.Pi / 180)).Mul4(mgl64.Scale3D(.5/16, .5/16, .5/16))
	if m, ok := s.itemModel(stack, world, false); ok {
		f.model(0, blockLit(m, params, shade))
	}
}

// Banner patterns by the letters that worlds store, drawn from formulas.
func bannerPattern(code string, x, y float64) bool {
	third := 1. / 3
	switch code {
	case "bs":
		return y > 1-third
	case "ts":
		return y < third
	case "ls":
		return x < third
	case "rs":
		return x > 1-third
	case "cs":
		return math.Abs(x-.5) < third/2
	case "ms":
		return math.Abs(y-.5) < third/2
	case "drs":
		return math.Abs(x-y) < .18
	case "dls":
		return math.Abs(x+y-1) < .18
	case "ss":
		return int(x*9)%2 == 1
	case "cr":
		return math.Abs(x-y) < .15 || math.Abs(x+y-1) < .15
	case "sc":
		return math.Abs(x-.5) < .12 || math.Abs(y-.5) < .07
	case "ld":
		return x < 1-y
	case "rud":
		return x > y
	case "lud":
		return x < y
	case "rd":
		return x > 1-y
	case "vh":
		return x < .5
	case "vhr":
		return x > .5
	case "hh":
		return y < .5
	case "hhb":
		return y > .5
	case "bl":
		return x < third && y > 1-third/2
	case "br":
		return x > 1-third && y > 1-third/2
	case "tl":
		return x < third && y < third/2
	case "tr":
		return x > 1-third && y < third/2
	case "bt":
		return y > .5 && math.Abs(x-.5) < (y-.5)
	case "tt":
		return y < .5 && math.Abs(x-.5) < (.5-y)
	case "mc":
		return math.Hypot((x-.5), (y-.5)*2) < .3
	case "mr":
		return math.Abs(x-.5)+math.Abs(y-.5)*1.4 < .4
	case "bo":
		return x < .1 || x > .9 || y < .05 || y > .95
	case "gra":
		return int(x*20+y*997)%10 > int(y*10)
	case "gru":
		return int(x*20+y*997)%10 < int(y*10)
	case "bri":
		return int(y*20)%2 == 0 && int(x*10+float64(int(y*10)%2)*2)%4 != 0
	}
	// A mark in the middle stands for the pictures.
	return math.Hypot((x-.5), (y-.5)*2) < .22
}

func (s *session) drawBanner(f *frame, at protocol.BlockPos, state blockState, data map[string]any, level float64) {
	yaw, wall := standing(state.name, state.props)
	out, right := planeAxes(yaw)
	// The middle of the cloth, which is 20 by 40 and drawn at two thirds.
	center := blockCenter(at).Add(vec{0, .5, 0})
	if wall {
		center = blockCenter(at).Add(vec{0, -.4792, 0}).Sub(out.Mul(.5))
	}
	im := newPicture(20, 40)
	base := dyeColors[nbtInt(data["Base"], 15)&15]
	patterns := nbtList(data["Patterns"])
	for y := range 40 {
		for x := range 20 {
			color := base
			for _, raw := range patterns[:min(len(patterns), 16)] {
				p := nbtMap(raw)
				if bannerPattern(nbtString(p["Pattern"]), (float64(x)+.5)/20, (float64(y)+.5)/40) {
					color = dyeColors[nbtInt(p["Color"], 0)&15]
				}
			}
			o := im.PixOffset(x, y)
			im.Pix[o], im.Pix[o+1], im.Pix[o+2], im.Pix[o+3] = uint8(color>>16), uint8(color>>8), uint8(color), 255
		}
	}
	for _, lift := range []float32{.06, .05} {
		c := center.Add(out.Mul(lift))
		r, down := right.Mul(.4167), vec{0, .8333, 0}
		f.quad([4]vec{c.Sub(r).Add(down), c.Add(r).Add(down), c.Add(r).Sub(down), c.Sub(r).Sub(down)},
			[4][2]float32{{0, 0}, {20, 0}, {20, 40}, {0, 40}}, paint{tex: im, color: [4]float64{level, level, level, 1}})
	}
}

var headColors = []uint32{0xc9c9c9, 0x3a3a3a, 0x5b8c4a, 0xd9a877, 0x58b558, 0x222226, 0xe8a88c}

func (s *session) drawHead(f *frame, at protocol.BlockPos, state blockState, data map[string]any, params tuning, level float64) {
	yaw := nbtFloat(data["Rotation"], nbtFloat(data["Rot"], 0)*22.5)
	center := vec{float32(at[0]) + .5, float32(at[1]), float32(at[2]) + .5}
	if d := facing(state.props); d != "up" && d != "down" {
		turn := map[string]float64{"south": 0, "west": 90, "north": 180, "east": 270}[d]
		out, _ := planeAxes(turn)
		center, yaw = center.Sub(out.Mul(.25)).Add(vec{0, .25, 0}), turn
	}
	kind := nbtInt(data["SkullType"], -1)
	for i, name := range []string{"skeleton_skull", "wither_skeleton", "zombie_head", "player_head", "creeper_head", "dragon_head", "piglin_head"} {
		if strings.Contains(state.name, name) {
			kind = i
		}
	}
	c := rgb(headColors[max(0, min(len(headColors)-1, kind))])
	m := posedModel{textures: []*image.NRGBA{whitePixel}}
	world := entityMatrix(center, yaw, 1)
	box := func(lo, hi mgl64.Vec3, color [3]float32) {
		for face := range 6 {
			q := quad{color: [4]float32{color[0], color[1], color[2], 1}, shade: 1}
			for k, p := range faceCorners(face, lo, hi) {
				q.corners[k] = transform(world, p)
			}
			q.normal = q.corners[3].Sub(q.corners[0]).Cross(q.corners[1].Sub(q.corners[0])).Normalize()
			m.quads = append(m.quads, q)
		}
	}
	box(mgl64.Vec3{-4, 0, -4}, mgl64.Vec3{4, 8, 4}, c)
	dark := [3]float32{c[0] * .15, c[1] * .15, c[2] * .15}
	box(mgl64.Vec3{-3, 3.5, -4.1}, mgl64.Vec3{-1, 5, -4}, dark)
	box(mgl64.Vec3{1, 3.5, -4.1}, mgl64.Vec3{3, 5, -4}, dark)
	box(mgl64.Vec3{-1.5, 1, -4.1}, mgl64.Vec3{1.5, 2, -4}, dark)
	f.model(0, blockLit(m, params, level))
}

// crackPictures grow from a few lines to many, in ten steps.
var crackPictures = func() [10]*imageNRGBA {
	var out [10]*imageNRGBA
	for step := range out {
		im := newPicture(16, 16)
		for branch := range 3 + step*2 {
			x, y := 8., 8.
			angle := float64(branch) * 2.39996
			for i := range 3 + step {
				angle += math.Sin(float64(branch*7+i*3)) * .7
				x, y = x+math.Cos(angle), y+math.Sin(angle)
				if x < 0 || y < 0 || x >= 16 || y >= 16 {
					break
				}
				o := im.PixOffset(int(x), int(y))
				copy(im.Pix[o:], []uint8{20, 20, 20, 190})
			}
		}
		out[step] = im
	}
	return out
}()

func (s *session) drawCracks(f *frame) {
	for at, c := range s.screen.cracks {
		tex := crackPictures[min(9, int(c.progress(s.tick)*10))]
		origin := vec{float32(at[0]), float32(at[1]), float32(at[2])}
		m := s.model(s.block(int(at[0]), int(at[1]), int(at[2])))
		for _, b := range m.selection {
			for side := range 6 {
				var corners [4]vec
				for k, p := range sideCorners(side) {
					for axis := range 3 {
						// A little outside, so that it lies on the block.
						p[axis] = b.Min[axis] + p[axis]*(b.Max[axis]-b.Min[axis]) + (p[axis]-.5)*.006
					}
					corners[k] = origin.Add(vec{float32(p[0]), float32(p[1]), float32(p[2])})
				}
				f.quad(corners, [4][2]float32{{0, 0}, {16, 0}, {16, 16}, {0, 16}}, paint{tex: tex, mode: paintBlend, color: white})
			}
		}
	}
}

// drawWeather draws streaks of rain around the camera where the sky is open.
func (s *session) drawWeather(f *frame) {
	if s.sky.rain <= 0 || s.data.Dimension != 0 {
		return
	}
	eye := f.cam.eye
	cx, cz := floor(eye[0]), floor(eye[2])
	snow := false
	if b, ok := s.registry.biomes[s.biomeAt(cx, floor(eye[1]), cz)]; ok {
		if !b.Rain {
			return
		}
		snow = b.Temperature < .15
	}
	for dx := -10; dx <= 10; dx++ {
		for dz := -10; dz <= 10; dz++ {
			h := uint32((cx+dx)*73856093 ^ (cz+dz)*19349663)
			h = (h ^ h>>13) * 1274126177
			if float32(h>>8&255)/255 > s.sky.rain {
				continue
			}
			x, z := float32(cx+dx)+float32(h>>16&15)/16, float32(cz+dz)+float32(h>>20&15)/16
			speed := uint32(14)
			if snow {
				speed = 2
			}
			fall := float32((uint32(s.tick)*speed+h>>4)%160) / 10
			y := eye[1] + 8 - fall
			if sky, _ := s.light.at(floor(x), floor(y), floor(z)); sky < 15 {
				continue
			}
			p := paint{mode: paintBlend, color: [4]float64{.62, .7, .86, .5}}
			if snow {
				p.color = [4]float64{1, 1, 1, .9}
				f.line(vec{x, y, z}, vec{x, y - .06, z}, 2, p)
				continue
			}
			f.line(vec{x, y, z}, vec{x, y - .9, z}, 1, p)
		}
	}
}
