package bedrock

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

type itemStack = protocol.ItemStack

// attachable is the model of an item that is held or worn. It is animated like
// an entity, and its bones hang on those of its holder.
type attachable struct {
	entity *clientEntity
	// when names the holders that this model is for.
	when map[string]*molang
}

// An attachable names the items it is for, with a condition for each, or is for
// the item of its identifier.
func (a *assets) parseAttachable(name string, data []byte) error {
	var file struct {
		Attachable *struct {
			Description json.RawMessage
		} `json:"minecraft:attachable"`
	}
	if err := decodeJSON(data, &file); err != nil {
		return err
	}
	if file.Attachable == nil {
		return nil
	}
	e, err := a.readEntity(name, file.Attachable.Description)
	if err != nil {
		return err
	}
	var items struct{ Item json.RawMessage }
	if err := json.Unmarshal(file.Attachable.Description, &items); err != nil {
		return err
	}
	at := &attachable{entity: e, when: map[string]*molang{}}
	var byName map[string]json.RawMessage
	if len(items.Item) > 0 {
		var one string
		if json.Unmarshal(items.Item, &one) == nil {
			at.when[one] = nil
		} else if err := json.Unmarshal(items.Item, &byName); err != nil {
			return fmt.Errorf("item: %w", err)
		}
	}
	for item, raw := range byName {
		if at.when[item], err = compileField(raw); err != nil {
			return fmt.Errorf("item %s: %w", item, err)
		}
	}
	if len(at.when) == 0 {
		at.when[e.id] = nil
	}
	for item := range at.when {
		a.attachables[item] = append(a.attachables[item], at)
	}
	return nil
}

// worn is the model of one slot: an attachable, or a plain item.
type wornItem struct {
	name     string
	animator *animator
	posed    *posedModel
	first    bool
	stack    itemStack
	problem  string
}

var slotContext = [7]string{"main_hand", "off_hand", "head", "chest", "legs", "feet", "body"}

func (s *session) attachableFor(name string, h *actorHost) *attachable {
	if s.assets == nil {
		return nil
	}
	for _, at := range s.assets.attachables[name] {
		when := at.when[name]
		if when == nil || when.eval(h.scope()).truth() {
			return at
		}
	}
	return nil
}

// holdItems animates what an entity holds and wears.
func (s *session) holdItems(a *actor, view *actorView) {
	def := a.animator.entity
	for slot := range a.items {
		stack := s.worn(a, slot)
		first := a == s.own && s.freeCamera == nil
		if stack.Count == 0 || !def.wears || def.bare && slot >= slotHead {
			if stack.Count > 0 && !def.wears {
				a.animator.problem("%s has items that no client shows, as its client entity does not enable_attachables", def.id)
			}
			a.items[slot] = nil
			continue
		}
		name := s.itemName(stack.NetworkID)
		w := a.items[slot]
		if w == nil || w.name != name || w.first != first {
			w = &wornItem{name: name, first: first}
			h := &actorHost{m: a.animator, a: view}
			if at := s.attachableFor(name, h); at != nil {
				w.animator = newAnimator(at.entity, s.assets, uint64(a.unique)+uint64(slot)*7919)
				w.animator.context = map[string]value{"item_slot": text(slotContext[slot]), "is_first_person": boolean(first),
					"owning_entity": {ref: entityRef{a.ID}}}
			}
			a.items[slot] = w
		}
		w.stack = stack
		if w.animator == nil {
			continue
		}
		w.animator.item = stack
		w.animator.tick(view)
		for _, e := range w.animator.emits {
			s.emitWith(e.effect, s.feetOf(a).Add(vec{0, a.Height * .6, 0}), func(em *emitter) {
				em.vars, em.bound, em.actor = e.vars, e.bind, a.ID
			})
		}
		w.animator.emits = nil
	}
}

// holder is the skeleton that attachables hang on, in the space of its model.
type holder struct {
	bones  map[string]mgl64.Mat4
	pivots map[string]mgl64.Vec3
}

func holderOf(g *geometry, pose []boneTransform) *holder {
	h := &holder{map[string]mgl64.Mat4{}, map[string]mgl64.Vec3{}}
	for i, m := range g.boneMatrices(pose) {
		h.bones[g.bones[i].name], h.pivots[g.bones[i].name] = m, g.bones[i].pivot
	}
	return h
}

// boundDrop is how far below its own numbers a bound bone is drawn. The
// attachables of the documentation are made for it.
const boundDrop = 24

// attach gives the bones of an attachable their place on a holder: a bound bone
// takes the holder's pivot as its origin, one of the same name as a bone of the
// holder moves with that, and the others hang on their parents.
func (g *geometry) attach(h *holder, pose []boneTransform, sc *scope) []mgl64.Mat4 {
	out := make([]mgl64.Mat4, len(g.bones))
	for i, b := range g.bones {
		p := pose[i]
		local := mgl64.Translate3D(p.position[0], p.position[1], p.position[2]).
			Mul4(around(b.pivot, rotation(b.rotation.Add(p.rotation)).Mul4(mgl64.Scale3D(p.scale[0], p.scale[1], p.scale[2]))))
		base := mgl64.Ident4()
		bound := ""
		if b.binding != nil {
			bound = strings.ToLower(b.binding.eval(sc).s)
		}
		// The game's own crossbow is bound to the bone that it is named after. Its
		// numbers are those of a bound bone only before the eyes.
		named := bound == b.name && !known(sc.context, "is_first_person").truth()
		if m, ok := h.bones[bound]; ok && bound != "" && !named {
			at := h.pivots[bound]
			base = m.Mul4(mgl64.Translate3D(at[0], at[1]-boundDrop, at[2]))
		} else if m, ok := h.bones[b.name]; ok {
			// Its pivot is the holder's, as the bow's lies at the feet.
			off := h.pivots[b.name].Sub(b.pivot)
			base = m.Mul4(mgl64.Translate3D(off[0], off[1], off[2]))
		} else if b.parentIndex >= 0 {
			base = out[b.parentIndex]
		} else if m, ok := h.bones[b.parent]; ok {
			base = m
		}
		out[i] = base.Mul4(local)
	}
	return out
}

// attachedModel places an attachable on a holder.
func (w *wornItem) model(world mgl64.Mat4, h *holder) (posedModel, error) {
	m := w.animator
	out := posedModel{landmarks: map[string]vec{}}
	if len(m.pose) == 0 {
		return out, fmt.Errorf("no render controller produced a model for %s", m.entity.id)
	}
	host := &actorHost{m: m, a: m.view}
	for _, r := range m.pose {
		im, err := m.assets.texture(r.texture)
		if err != nil {
			m.problem("%v", err)
			return out, err
		}
		if r.dyed {
			im = m.assets.dyed(im, uint32(nbtInt(w.stack.NBTData["customColor"], leatherColor)))
		}
		tex := len(out.textures)
		out.textures = append(out.textures, r.tint.apply(im))
		host.geometry = r.geometry
		bones := r.geometry.attach(h, r.pose, host.scope())
		p := r.geometry.poseBones(world, bones, r.pose, tex, im, r.materials, .4)
		m.standUp(&p, r, world, bones, tex, im)
		r.uvAnim.apply(p.quads, im)
		out.quads = append(out.quads, p.quads...)
	}
	return out, nil
}

// leatherColor is that of leather without a dye.
const leatherColor = 0xa06540

type dyedKey struct {
	im    *image.NRGBA
	color uint32
}

// dyed gives the texture of leather armour its colour. Pixels that are nearly
// clear are buckles, which keep their own.
func (a *assets) dyed(im *image.NRGBA, color uint32) *image.NRGBA {
	key := dyedKey{im, color & 0xffffff}
	if out := a.dyes[key]; out != nil {
		return out
	}
	tone := rgb8(color)
	out := image.NewNRGBA(im.Rect)
	for o := 0; o+3 < len(im.Pix); o += 4 {
		copy(out.Pix[o:o+4], im.Pix[o:o+4])
		switch {
		case im.Pix[o+3] >= 128:
			for k := range 3 {
				out.Pix[o+k] = uint8(int(im.Pix[o+k]) * int(tone[k]) / 255)
			}
		case im.Pix[o+3] > 0:
			out.Pix[o+3] = 255
		}
	}
	if a.dyes == nil || len(a.dyes) >= 256 {
		a.dyes = map[dyedKey]*image.NRGBA{}
	}
	a.dyes[key] = out
	return out
}

// standUp adds the texture_meshes of a model.
func (m *animator) standUp(p *posedModel, r renderedModel, world mgl64.Mat4, bones []mgl64.Mat4, tex int, im *image.NRGBA) {
	for i, b := range r.geometry.bones {
		if r.pose[i].hidden {
			continue
		}
		for _, mesh := range b.meshes {
			shape := im
			if name, ok := m.entity.textures[mesh.texture]; ok {
				if own, err := m.assets.texture(name); err == nil {
					shape = own
				}
			}
			place := world.Mul4(bones[i]).Mul4(mesh.place)
			for _, side := range m.assets.extrude(shape) {
				p.side(place, side.corners, side.uv, tex, [4]float32{}, paintCutout)
			}
		}
	}
}

func (u uvAnim) apply(quads []quad, im *image.NRGBA) {
	if !u.set {
		return
	}
	size := [2]float64{float64(im.Rect.Dx()), float64(im.Rect.Dy())}
	for i := range quads {
		for k := range 4 {
			for j := range 2 {
				quads[i].uv[k][j] = float32(float64(quads[i].uv[k][j])*u.scale[j] + u.offset[j]*size[j])
			}
		}
	}
}

// wornModels are the models of everything an entity holds and wears. eyes is how
// the own player sees itself, or nil.
func (s *session) wornModels(a *actor, world mgl64.Mat4, h *holder, eyes *firstPerson) []posedModel {
	var out []posedModel
	lit := a.animator != nil && a.animator.entity.litItems
	defer func() {
		for _, m := range out {
			for i := range m.quads {
				m.quads[i].bright = m.quads[i].bright || lit
			}
		}
	}()
	for slot, w := range a.items {
		if w == nil {
			continue
		}
		if w.animator != nil {
			m, err := w.model(world, h)
			if err == nil {
				out = append(out, m)
				w.posed = &m
				continue
			}
			w.problem = err.Error()
			s.problem("attachable of %s: %v", w.name, err)
		}
		if slot == slotMainHand || slot == slotOffHand {
			m, ok := posedModel{}, false
			if eyes != nil {
				m, ok = s.itemBeforeEyes(w.stack, eyes, boneOfSlot[slot])
			} else {
				m, ok = s.flatItem(w.stack, world, h, boneOfSlot[slot])
			}
			if ok {
				out = append(out, m)
			}
		}
	}
	return out
}

// flatItem is an item without a model of its own in a hand: its icon, or the
// block it places.
func (s *session) flatItem(stack itemStack, world mgl64.Mat4, h *holder, bone string) (posedModel, bool) {
	m, ok := h.bones[bone]
	if !ok {
		return posedModel{}, false
	}
	at := h.pivots[bone]
	def := s.registry.items[s.itemName(stack.NetworkID)]
	base := world.Mul4(m).Mul4(mgl64.Translate3D(at[0], at[1], at[2]))
	if def != nil && def.HandEquipped || isTool(s.itemName(stack.NetworkID)) {
		base = base.Mul4(mgl64.Translate3D(0, 1, -4)).Mul4(mgl64.HomogRotate3DX(-100 * math.Pi / 180)).Mul4(mgl64.HomogRotate3DY(math.Pi / 2)).
			Mul4(mgl64.HomogRotate3DZ(-45 * math.Pi / 180))
		return s.itemModel(stack, base.Mul4(mgl64.Scale3D(.85, .85, .85)), false)
	}
	base = base.Mul4(mgl64.Translate3D(0, 0, -4)).Mul4(mgl64.HomogRotate3DX(-70 * math.Pi / 180))
	return s.itemModel(stack, base.Mul4(mgl64.Scale3D(.5, .5, .5)), false)
}

func isTool(name string) bool {
	for _, suffix := range []string{"_sword", "_pickaxe", "_axe", "_shovel", "_hoe", "stick", "_rod", "_spear", "bone"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

// itemIcon is the picture of an item from the server's packs.
func (s *session) itemIcon(stack itemStack) *image.NRGBA {
	if s.assets == nil {
		return nil
	}
	name := s.itemName(stack.NetworkID)
	def := s.registry.items[name]
	tries := []string{}
	if def != nil && def.Icon != "" {
		tries = append(tries, def.Icon)
	}
	tries = append(tries, name, shortName(name), s.assets.iconAlias(shortName(name)))
	for _, alias := range tries {
		paths := s.assets.itemTex[strings.ToLower(alias)]
		if len(paths) == 0 {
			continue
		}
		if im, err := s.assets.texture(paths[min(len(paths)-1, int(stack.MetadataValue)*boolInt(len(paths) > 1))]); err == nil {
			return im
		} else if def != nil && def.Custom {
			s.problem("item %s: %v", name, err)
		}
	}
	if state, ok := s.blockOfItem(stack); ok {
		if m := s.model(state); len(m.boxes) > 0 && m.boxes[0].faces[sideNorth].tex != nil {
			return m.boxes[0].faces[sideNorth].tex.levels[0]
		}
	}
	return nil
}

// blockOfItem is the block that an item places.
func (s *session) blockOfItem(stack itemStack) (uint16, bool) {
	if stack.BlockRuntimeID == 0 {
		name := s.itemName(stack.NetworkID)
		if s.registered == nil || s.registered.blocks[name] == nil {
			return 0, false
		}
		raw, ok := s.registered.network(name, nil, s.hashed)
		if !ok {
			return 0, false
		}
		return s.material(raw), true
	}
	id := s.material(uint32(stack.BlockRuntimeID))
	return id, id != 0 && s.names[id] != "unknown"
}

// add puts a side with a texture into a model that is made of corners in a space
// of its own.
func (m *posedModel) add(world mgl64.Mat4, c [4]mgl64.Vec3, uv [4][2]float32, tex *image.NRGBA, color [4]float32, mode paintMode) {
	if m.side(world, c, uv, len(m.textures), color, mode) {
		m.textures = append(m.textures, tex)
	}
}

func (m *posedModel) side(world mgl64.Mat4, c [4]mgl64.Vec3, uv [4][2]float32, tex int, color [4]float32, mode paintMode) bool {
	q := quad{texture: tex, cutout: mode == paintCutout, blend: mode == paintBlend, color: color, uv: uv}
	for k := range 4 {
		q.corners[k] = transform(world, c[k])
	}
	n := q.corners[3].Sub(q.corners[0]).Cross(q.corners[1].Sub(q.corners[0]))
	if n.Len() == 0 {
		return false
	}
	q.normal = n.Normalize()
	q.shade = 1
	m.quads = append(m.quads, q)
	return true
}

// posedBlock is a block around the origin, 16 units wide.
func posedBlock(m *blockModel, world mgl64.Mat4) posedModel {
	out := posedModel{}
	face := func(f *facePaint, c [4]mgl64.Vec3, uv [4][2]float32) {
		color := [4]float32{f.color[0], f.color[1], f.color[2], 1}
		tex := whitePixel
		if f.tex != nil {
			tex = f.tex.levels[0]
		}
		for k := range uv {
			uv[k][0], uv[k][1] = uv[k][0]*float32(tex.Rect.Dx()), uv[k][1]*float32(tex.Rect.Dy())
		}
		for k := range c {
			c[k] = c[k].Sub(mgl64.Vec3{.5, .5, .5}).Mul(16)
		}
		out.add(world, c, uv, tex, color, f.mode)
	}
	for i := range m.boxes {
		b := &m.boxes[i]
		for side := range 6 {
			c := sideCorners(side)
			var uv [4][2]float32
			for k := range c {
				for axis := range 3 {
					c[k][axis] = float64(b.lo[axis]) + c[k][axis]*float64(b.hi[axis]-b.lo[axis])
				}
				uv[k][0], uv[k][1] = sideUV(side, vec{float32(c[k][0]), float32(c[k][1]), float32(c[k][2])})
			}
			face(&b.faces[side], c, uv)
		}
	}
	for i := range m.quads {
		q := &m.quads[i]
		to := func(v vec) mgl64.Vec3 { return mgl64.Vec3{float64(v[0]), float64(v[1]), float64(v[2])} }
		face(&q.face, [4]mgl64.Vec3{to(q.corner), to(q.corner.Add(q.u)), to(q.corner.Add(q.u).Add(q.v)), to(q.corner.Add(q.v))}, q.uv)
	}
	return out
}

// itemModel is an item around the origin, 16 units wide.
func (s *session) itemModel(stack itemStack, world mgl64.Mat4, flat bool) (posedModel, bool) {
	if id, ok := s.blockOfItem(stack); ok && !flat {
		if out := posedBlock(s.model(id), world); len(out.quads) > 0 {
			return out, true
		}
	}
	out := posedModel{}
	tex := s.itemIcon(stack)
	color := [4]float32{1, 1, 1, 1}
	if tex == nil {
		tex = whitePixel
		c := rgb(nameColor(shortName(s.itemName(stack.NetworkID))))
		color = [4]float32{c[0], c[1], c[2], 1}
	}
	w, h := float64(tex.Rect.Dx()), float64(tex.Rect.Dy())
	half := 8.0
	if tex == whitePixel {
		half = 5
	}
	place := world.Mul4(mgl64.Translate3D(-half, half, -.5)).Mul4(mgl64.Scale3D(2*half/w, -2*half/h, 1)).
		Mul4(mgl64.Mat4FromCols(mgl64.Vec4{1, 0, 0, 0}, mgl64.Vec4{0, 0, 1, 0}, mgl64.Vec4{0, 1, 0, 0}, mgl64.Vec4{0, 0, 0, 1}))
	for _, side := range s.assets.extrude(tex) {
		out.side(place, side.corners, side.uv, 0, color, paintCutout)
	}
	out.textures = []*image.NRGBA{tex}
	return out, true
}

// An extrusion is a side of a picture that is made a pixel thick: X and Z are
// its columns and rows, and Y its depth.
type extrusion struct {
	corners [4]mgl64.Vec3
	uv      [4][2]float32
}

// extrude gives a picture its two sides and the rim between them.
func (a *assets) extrude(im *image.NRGBA) []extrusion {
	if a != nil && a.extruded[im] != nil {
		return a.extruded[im]
	}
	w, h := float64(im.Rect.Dx()), float64(im.Rect.Dy())
	u, v := float32(w), float32(h)
	out := []extrusion{}
	for y := range 2 {
		y := float64(y)
		out = append(out, extrusion{[4]mgl64.Vec3{{0, y, 0}, {w, y, 0}, {w, y, h}, {0, y, h}}, [4][2]float32{{0, 0}, {u, 0}, {u, v}, {0, v}}})
	}
	for _, r := range rimOf(im) {
		x0, y0, x1, y1 := float64(r.x0), float64(r.y0), float64(r.x1), float64(r.y1)
		from, to := [2]float32{float32(r.x0) + r.u, float32(r.y0) + r.v}, [2]float32{float32(r.x1) + r.u, float32(r.y1) + r.v}
		out = append(out, extrusion{[4]mgl64.Vec3{{x0, 0, y0}, {x1, 0, y1}, {x1, 1, y1}, {x0, 1, y0}}, [4][2]float32{from, to, to, from}})
	}
	if a != nil {
		a.extruded[im] = out
	}
	return out
}

// A rim is a run of pixels' edges where a picture ends. u and v lead from the
// edge into the pixels beside it.
type rim struct {
	x0, y0, x1, y1 int
	u, v           float32
}

const maxRimSide = 64

func rimOf(im *image.NRGBA) []rim {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	if w > maxRimSide || h > maxRimSide {
		return nil
	}
	full := func(x, y int) bool {
		return x >= 0 && y >= 0 && x < w && y < h && im.Pix[im.PixOffset(im.Rect.Min.X+x, im.Rect.Min.Y+y)+3] >= 128
	}
	out := []rim{}
	run := func(length int, edge func(i int) bool, put func(from, to int)) {
		from := -1
		for i := 0; i <= length; i++ {
			on := i < length && edge(i)
			if on && from < 0 {
				from = i
			} else if !on && from >= 0 {
				put(from, i)
				from = -1
			}
		}
	}
	for y := range h {
		run(w, func(x int) bool { return full(x, y) && !full(x, y-1) }, func(from, to int) { out = append(out, rim{from, y, to, y, 0, .5}) })
		run(w, func(x int) bool { return full(x, y) && !full(x, y+1) }, func(from, to int) { out = append(out, rim{from, y + 1, to, y + 1, 0, -.5}) })
	}
	for x := range w {
		run(h, func(y int) bool { return full(x, y) && !full(x-1, y) }, func(from, to int) { out = append(out, rim{x, from, x, to, .5, 0}) })
		run(h, func(y int) bool { return full(x, y) && !full(x+1, y) }, func(from, to int) { out = append(out, rim{x + 1, from, x + 1, to, -.5, 0}) })
	}
	return out
}

var whitePixel = func() *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	copy(im.Pix, []uint8{255, 255, 255, 255})
	return im
}()

// paintings by name, as wide and high in blocks as the game has them.
var paintingSizes = map[string][2]int{"Kebab": {1, 1}, "Aztec": {1, 1}, "Alban": {1, 1}, "Aztec2": {1, 1}, "Bomb": {1, 1}, "Plant": {1, 1}, "Wasteland": {1, 1},
	"Wanderer": {1, 2}, "Graham": {1, 2}, "Prairie_Ride": {1, 2}, "Pool": {2, 1}, "Courbet": {2, 1}, "Sunset": {2, 1}, "Sea": {2, 1}, "Creebet": {2, 1},
	"Match": {2, 2}, "Bust": {2, 2}, "Stage": {2, 2}, "Void": {2, 2}, "SkullAndRoses": {2, 2}, "Wither": {2, 2}, "Earth": {2, 2}, "Wind": {2, 2}, "Fire": {2, 2}, "Water": {2, 2},
	"Baroque": {2, 2}, "Humble": {2, 2}, "Bouquet": {3, 3}, "Cavebird": {3, 3}, "Cotan": {3, 3}, "Endboss": {3, 3}, "Fern": {3, 3}, "Owlemons": {3, 3},
	"Sunflowers": {3, 3}, "Tides": {3, 3}, "Backyard": {3, 4}, "Pond": {3, 4}, "Changing": {4, 2}, "Finding": {4, 2}, "Lowmist": {4, 2}, "Passage": {4, 2},
	"Fighters": {4, 2}, "Skeleton": {4, 3}, "DonkeyKong": {4, 3}, "Pointer": {4, 4}, "Pigscene": {4, 4}, "BurningSkull": {4, 4}, "Orb": {4, 4}, "Unpacked": {4, 4}, "Dennis": {3, 3}}

// paintingFront is where a picture looks.
func paintingFront(direction int32) vec {
	return [4]vec{{0, 0, 1}, {-1, 0, 0}, {0, 0, -1}, {1, 0, 0}}[direction&3]
}

// drawPainting draws a canvas with a picture of a pack, or a plain one with its name.
func (s *session) drawPainting(f *frame, a *actor, owner uint32, light float64) {
	size, known := paintingSizes[a.painting]
	if !known {
		size = [2]int{1, 1}
	}
	w, h := float32(size[0])/2, float32(size[1])/2
	out := paintingFront(a.direction)
	right := vec{0, 1, 0}.Cross(out)
	center := a.Position.Add(out.Mul(.03))
	corner := func(x, y, z float32) vec { return center.Add(right.Mul(x * w)).Add(vec{0, y * h, 0}).Add(out.Mul(z)) }
	front := [4]vec{corner(-1, 1, .03), corner(1, 1, .03), corner(1, -1, .03), corner(-1, -1, .03)}
	wood := paint{color: [4]float64{.42 * light, .29 * light, .16 * light, 1}, owner: owner}
	f.quad([4]vec{corner(-1, 1, 0), corner(1, 1, 0), corner(1, -1, 0), corner(-1, -1, 0)}, [4][2]float32{}, wood)
	if s.assets != nil {
		if im, err := s.assets.texture("textures/painting/" + strings.ToLower(a.painting)); err == nil {
			tw, th := float32(im.Rect.Dx()), float32(im.Rect.Dy())
			f.quad(front, [4][2]float32{{0, 0}, {tw, 0}, {tw, th}, {0, th}}, paint{tex: im, color: [4]float64{light, light, light, 1}, owner: owner})
			return
		}
	}
	// Without its picture a painting is one colour and its name.
	c := rgb(nameColor(a.painting))
	f.quad(front, [4][2]float32{}, paint{color: [4]float64{float64(c[0]) * light, float64(c[1]) * light, float64(c[2]) * light, 1}, owner: owner})
	s.drawPlate(f, plate{text: a.painting, at: center.Add(out.Mul(.05)), right: right, up: vec{0, 1, 0}, size: min(.02, 2*w/80), color: 0xffffff, alpha: 1, gap: 2})
}

// playedAnimation is an animation that the server started on an entity.
type playedAnimation struct {
	Animation  string  `json:"animation"`
	Next       string  `json:"next_state"`
	Stop       string  `json:"stop_expression"`
	StopFormat int32   `json:"stop_version"`
	Controller string  `json:"controller"`
	BlendOut   float32 `json:"blend_out"`
	Tick       uint64  `json:"tick"`
	// State is playing, fading, ended, or why it does not play.
	State   string  `json:"state"`
	Seconds float64 `json:"seconds"`
}

func (r *playedRun) seconds() float64 {
	if r.run != nil {
		return round3(r.run.time)
	}
	if r.clock != nil {
		return round3(r.clock.elapsed)
	}
	return 0
}

func (s *session) animateEntity(p *packet.AnimateEntity) {
	for _, id := range p.EntityRuntimeIDs[:min(len(p.EntityRuntimeIDs), maxActors)] {
		a := s.actorOrSelf(id)
		if a == nil {
			continue
		}
		play := playedAnimation{clip(p.Animation, 512), clip(p.NextState, 512), clip(p.StopCondition, 4096), p.StopConditionVersion, clip(p.Controller, 512),
			p.BlendOutTime, s.tick, "waiting", 0}
		if a.animator != nil {
			a.animator.playOn(&play)
			if play.State == "waiting" {
				play.State = "playing"
			} else {
				s.problem("AnimateEntity: animation %s is in no pack of the server", play.Animation)
			}
		} else if s.assets != nil && s.assets.entities[a.Kind] == nil && a.Kind != "minecraft:player" {
			play.State = "no model"
		}
		if len(a.Played) == 8 {
			a.Played = a.Played[1:]
		}
		a.Played = append(a.Played, play)
	}
}

// playedView updates what the state says of the animations.
func (m *animator) playedView(list []playedAnimation) []playedAnimation {
	for i := range list {
		p := &list[i]
		if p.State == "waiting" {
			p.State = "playing"
		}
		if p.State != "playing" && p.State != "fading" {
			continue
		}
		p.State = "ended"
		for _, r := range m.played {
			if r.name == p.Animation && r.controller == p.Controller {
				p.State, p.Seconds = "playing", r.seconds()
				if r.fading {
					p.State = "fading"
				}
			}
		}
	}
	return list
}

func entityTurn(yaw, pitch float32) mgl64.Mat4 {
	return mgl64.HomogRotate3DY(-float64(yaw) * math.Pi / 180).Mul4(mgl64.HomogRotate3DX(float64(pitch) * math.Pi / 180))
}
