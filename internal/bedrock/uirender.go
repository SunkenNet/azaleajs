package bedrock

import (
	"image"
	"maps"
	"math"
	"slices"
	"strings"

	"azaleajs/internal/bedrock/jsonui"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// Some controls are drawn by code of the client, which the UI files call by
// name. Those that show nothing that a server sends are left out in silence.
var renderers map[string]func(*painter, jsonui.Item)

func init() {
	renderers = map[string]func(*painter, jsonui.Item){
		"hotbar_slots_renderer":   drawHotbarSlots,
		"heart_renderer":          drawHearts,
		"hunger_renderer":         drawHunger,
		"armor_renderer":          drawArmor,
		"bubbles_renderer":        drawBubbles,
		"mob_effects_renderer":    drawEffects,
		"inventory_item_renderer": drawItemControl,
		"hover_text_renderer":     drawHoverText,
		"progress_bar_renderer":   drawProgress,
		"gradient_renderer":       drawGradient,
		"locator_bar":             drawLocatorBar,
		"actor_portrait_renderer": drawPortrait,
	}
	for _, name := range []string{"vignette_renderer", "cursor_renderer", "hud_player_renderer", "horse_jump_renderer", "dash_renderer", "horse_heart_renderer", "hotbar_cooldown_renderer",
		"flying_item_renderer", "camera_renderer", "progress_indicator_renderer", "debug_screen_renderer", "panorama_renderer", "paper_doll_renderer", "live_player_renderer",
		"name_tag_renderer", "bundle_tooltip_renderer", "editor_gizmo_renderer", "editor_compass_renderer", "editor_volume_highlight_renderer"} {
		renderers[name] = func(*painter, jsonui.Item) {}
	}
}

// iconRow draws icons of nine by nine pixels beside each other, eight apart.
func (p *painter) iconRow(it jsonui.Item, name string, x, y float64) {
	p.icon("textures/ui/"+name, jsonui.Box{X: it.Box.X + x, Y: it.Box.Y + y, W: 9, H: 9}, stamp{tint: [3]float64{1, 1, 1}, alpha: it.Alpha, clip: p.area(it.Clip)})
}

func drawHotbarSlots(p *painter, it jsonui.Item) {
	for i := range 9 {
		p.icon("textures/ui/hotbar_"+string(rune('0'+i)), jsonui.Box{X: it.Box.X + float64(i*20), Y: it.Box.Y, W: 20, H: 22}, stamp{tint: [3]float64{1, 1, 1}, alpha: it.Alpha, clip: p.area(it.Clip)})
	}
}

func (s *session) hasEffect(name string) bool {
	for _, e := range s.self().activeEffects(s.tick) {
		if shortName(e.Name) == name {
			return true
		}
	}
	return false
}

// Two points are one icon, and ten of them a row.
const maxIconRows = 10

func drawHearts(p *painter, it jsonui.Item) {
	s := p.s
	most := 20.
	if m := s.self().MaxHealth; m != nil && *m > 0 {
		most = float64(*m)
	}
	full, half := "heart", "heart_half"
	for _, kind := range []string{"poison", "wither"} {
		if s.hasEffect(kind) {
			full, half = kind+"_heart", kind+"_heart_half"
		}
	}
	extra := float64(s.self().Attribute["minecraft:absorption"])
	hearts := int(math.Ceil(min(most, 20*maxIconRows) / 2))
	all := hearts + int(math.Ceil(max(0, min(extra, 20))/2))
	for i := range all {
		x, y := float64(i%10*8), float64(-10*(i/10))
		p.iconRow(it, "heart_background", x, y)
		points, whole, part := math.Ceil(float64(s.health))-float64(2*i), full, half
		if i >= hearts {
			points, whole, part = math.Ceil(extra)-float64(2*(i-hearts)), "absorption_heart", "absorption_heart_half"
		}
		if points >= 2 {
			p.iconRow(it, whole, x, y)
		} else if points >= 1 {
			p.iconRow(it, part, x, y)
		}
	}
}

func drawHunger(p *painter, it jsonui.Item) {
	name := "hunger"
	if p.s.hasEffect("hunger") {
		name = "hunger_effect"
	}
	for i := range 10 {
		x := float64(-8 - 8*i)
		p.iconRow(it, name+"_background", x, 0)
		if points := math.Ceil(float64(p.s.food)) - float64(2*i); points >= 2 {
			p.iconRow(it, name+"_full", x, 0)
		} else if points >= 1 {
			p.iconRow(it, name+"_half", x, 0)
		}
	}
}

// The protection of armour by its name. A pack's own pieces say it themselves.
var armorPoints = map[string][4]int{"leather": {1, 3, 2, 1}, "golden": {2, 5, 3, 1}, "chainmail": {2, 5, 4, 1}, "iron": {2, 6, 5, 2}, "copper": {2, 4, 3, 1},
	"diamond": {3, 8, 6, 3}, "netherite": {3, 8, 6, 3}, "turtle": {2, 0, 0, 0}}

func (s *session) armorValue() int {
	sum := 0
	for i, it := range s.slots(protocol.WindowIDArmour) {
		if it.Stack.Count == 0 || i > 3 {
			continue
		}
		name := s.itemName(it.Stack.NetworkID)
		if def := s.registry.items[name]; def != nil && def.Custom {
			sum += nbtInt(nbtMap(def.Components["minecraft:wearable"])["protection"], 0)
			continue
		}
		material, _, _ := strings.Cut(shortName(name), "_")
		sum += armorPoints[material][i]
	}
	return sum
}

// drawArmor stands a row above the hearts.
func drawArmor(p *painter, it jsonui.Item) {
	points := p.s.armorValue()
	for i := range 10 {
		name := "armor_empty"
		if points >= 2*i+2 {
			name = "armor_full"
		} else if points == 2*i+1 {
			name = "armor_half"
		}
		p.iconRow(it, name, float64(8*i), -10)
	}
}

func (s *session) air() (left, most float64) {
	own := s.self()
	left, most = 300, 300
	if v, ok := own.meta[protocol.EntityDataKeyAirSupplyMax].(int16); ok && v > 0 {
		most, left = float64(v), float64(v)
	}
	if v, ok := own.meta[protocol.EntityDataKeyAirSupply].(int16); ok {
		left = float64(v)
	}
	return left, most
}

func drawBubbles(p *painter, it jsonui.Item) {
	left, most := p.s.air()
	if left >= most {
		return
	}
	for i := range int(math.Ceil(max(0, left) / most * 10)) {
		p.iconRow(it, "bubble", float64(-8-8*i), 0)
	}
}

func drawEffects(p *painter, it jsonui.Item) {
	for i, e := range p.s.self().activeEffects(p.tick) {
		if !p.a.has("textures/ui/" + shortName(e.Name) + "_effect.png") {
			continue
		}
		box := jsonui.Box{X: it.Box.X + it.Box.W - 22, Y: it.Box.Y + float64(i*22), W: 18, H: 18}
		p.icon("textures/ui/"+shortName(e.Name)+"_effect", box, stamp{tint: [3]float64{1, 1, 1}, alpha: it.Alpha, clip: p.area(it.Clip)})
	}
}

// drawItemControl draws the item of a slot, whose place in its collection the
// control knows.
func drawItemControl(p *painter, it jsonui.Item) {
	at, ok := it.Prop("item_renderer_data").(slotItem)
	if !ok {
		return
	}
	stack := p.s.stackIn(at)
	if stack.Count == 0 {
		return
	}
	p.item(stack, it.Box, stamp{tint: [3]float64{1, 1, 1}, alpha: it.Alpha, clip: p.area(it.Clip)})
}

func (p *painter) item(stack itemStack, to jsonui.Box, st stamp) {
	size := p.area(to).Dx()
	im := p.s.slotIcon(stack, max(1, min(256, size)))
	p.put(im, 0, 0, float64(im.Rect.Dx()), float64(im.Rect.Dy()), to, st)
}

type iconKey struct {
	id, block int32
	meta      uint32
	size      int
}

// slotIcon is how a slot shows an item: its picture, or the block it places
// seen from above its edge.
func (s *session) slotIcon(stack itemStack, size int) *image.NRGBA {
	key := iconKey{stack.NetworkID, stack.BlockRuntimeID, stack.MetadataValue, size}
	if im := s.icons[key]; im != nil {
		return im
	}
	im := s.newSlotIcon(stack, size)
	if s.icons == nil || len(s.icons) > 2048 {
		s.icons = map[iconKey]*image.NRGBA{}
	}
	s.icons[key] = im
	return im
}

func (s *session) newSlotIcon(stack itemStack, size int) *image.NRGBA {
	id, block := s.blockOfItem(stack)
	if name := s.itemName(stack.NetworkID); block && len(s.assets.itemTex[strings.ToLower(shortName(name))]) == 0 {
		def := s.registry.items[name]
		if m := s.model(id); (def == nil || def.Icon == "") && (len(m.boxes) > 0 || len(m.quads) > 2) {
			if im := s.blockIcon(stack, size); im != nil {
				return im
			}
		}
	}
	if im := s.itemIcon(stack); im != nil {
		return im
	}
	// No pack has a picture. The first letters of its name stand for it.
	name := shortName(s.itemName(stack.NetworkID))
	if _, after, ok := strings.Cut(name, ":"); ok {
		name = after
	}
	im := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	back := rgb8(nameColor(name))
	for y := 2; y < 30; y++ {
		for x := 2; x < 30; x++ {
			copy(im.Pix[im.PixOffset(x, y):], []uint8{back[0], back[1], back[2], 255})
		}
	}
	line := splitLines(strings.ToUpper(name[:min(2, len(name))]))[0]
	s.assets.write(line, 16-s.assets.lineWidth(line), 8, 2, inkColor, 0, false, func(x, y int, c [3]uint8, _ float64) {
		if image.Pt(x, y).In(im.Rect) {
			copy(im.Pix[im.PixOffset(x, y):], []uint8{c[0], c[1], c[2], 255})
		}
	})
	return im
}

// drawPortrait shows who speaks in a dialogue, from the front and down to the
// waist. Where the client has it exactly is not known.
func drawPortrait(p *painter, it jsonui.Item) {
	d := p.s.screen.dialogue
	if d == nil || it.Alpha <= 0 {
		return
	}
	a := p.s.byUnique(d.unique)
	if a == nil || a.posed == nil && a.Kind != "minecraft:player" {
		return
	}
	var m posedModel
	if a.posed != nil && a.animator != nil && a.animator.entity != playerEntity {
		m = p.s.dressed(a)
	} else {
		m = p.s.person(a)
	}
	area := p.area(it.Box)
	w, h := min(area.Dx(), p.im.Rect.Dx()), min(area.Dy(), p.im.Rect.Dy())
	if w < 1 || h < 1 {
		return
	}
	const far = 64
	height := max(.1, a.Height)
	cam := newCamera(vec{}, a.shownYaw+180, 0, w, h, 70)
	cam.eye = p.s.feetOf(a).Add(vec{0, height * .72, 0}).Sub(cam.forward.Mul(far))
	cam.focal = far * float32(min(float64(h)/(float64(height)*.64), float64(w)/(float64(height)*.56)))
	p.put(cutOut(blockLit(m, iconTuning, 1), cam, w, h), 0, 0, float64(w), float64(h), it.Box, stamp{tint: [3]float64{1, 1, 1}, alpha: it.Alpha, clip: p.area(it.Clip)})
}

// How the client lights the sides of a block in a slot.
var iconTuning = tuning{Side: .8, Front: .6, Brightness: 1}

// blockIcon looks at a block's north and east sides from thirty degrees above.
// An edge of it takes ten of the sixteen pixels of a slot.
func (s *session) blockIcon(stack itemStack, size int) *image.NRGBA {
	name, edge := shortName(s.itemName(stack.NetworkID)), 10.
	id, _ := s.blockOfItem(stack)
	m, ok := posedModel{}, false
	if thin := strings.HasSuffix(name, "_pane") || strings.HasSuffix(name, "_bars"); thin {
		// These are shown as the piece between two blocks, and larger.
		if m, ok = s.paneModel(id); ok {
			edge = 12.5
		}
	}
	if !ok {
		stack.BlockRuntimeID = int32(s.networkID(s.facingViewer(id)))
		if m, ok = s.itemModel(stack, mgl64.Scale3D(1./16, 1./16, 1./16), false); !ok {
			return nil
		}
	}
	const far = 64
	sin, cos := math.Sincos(math.Pi / 6)
	half := math.Sqrt2 / 2
	forward := vec{float32(-cos * half), float32(-sin), float32(cos * half)}
	cam := camera{eye: forward.Mul(-far), forward: forward, right: vec{float32(-half), 0, float32(-half)}, up: vec{float32(-sin * half), float32(cos), float32(sin * half)},
		focal: float32(float64(size) * edge / 16 * far), width: float32(size), height: float32(size)}
	// Glass shows none of its sides from within.
	middle := vec{}
	for _, q := range m.quads {
		middle = middle.Add(q.corners[0]).Add(q.corners[2])
	}
	middle = middle.Mul(1 / float32(2*max(1, len(m.quads))))
	m.quads = slices.DeleteFunc(m.quads, func(q quad) bool {
		out := q.corners[0].Add(q.corners[2]).Mul(.5).Sub(middle)
		n := q.normal
		if n.Dot(out) < 0 {
			n = n.Mul(-1)
		}
		return q.blend && n.Dot(forward) > 0
	})
	return cutOut(blockLit(m, iconTuning, 1), cam, size, size)
}

// cutOut draws a model alone. What is see-through is drawn on black and on white,
// to know how much.
func cutOut(m posedModel, cam camera, w, h int) *image.NRGBA {
	on := func(ground uint8) *image.RGBA {
		f := newFrame(w, h, cam, nil)
		for i := range f.depth {
			f.depth[i] = math.MaxFloat32
		}
		for i := range f.im.Pix {
			f.im.Pix[i] = ground
		}
		f.model(1, m)
		f.composite()
		return f.im
	}
	black, white := on(0), on(255)
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(out.Pix); i += 4 {
		alpha := 255 - (int(white.Pix[i+1]) - int(black.Pix[i+1]))
		if alpha <= 0 {
			continue
		}
		for k := range 3 {
			out.Pix[i+k] = uint8(min(255, int(black.Pix[i+k])*255/alpha))
		}
		out.Pix[i+3] = uint8(min(255, alpha))
	}
	return out
}

// facingViewer is the state of a block whose front looks north, which is the
// right side of its icon.
func (s *session) facingViewer(id uint16) uint16 {
	state := s.stateOf(id)
	props, turned := maps.Clone(state.props), false
	front := int32(2)
	if strings.HasSuffix(state.name, "_rod") {
		// A rod stands.
		front = 1
	}
	for name, value := range map[string]any{"minecraft:cardinal_direction": "north", "minecraft:facing_direction": "north", "facing_direction": front, "direction": int32(2)} {
		if _, ok := props[name]; ok {
			props[name], turned = value, true
		}
	}
	if !turned || state.custom != nil {
		return id
	}
	raw, ok := s.registered.network(fullName(state.name), props, s.hashed)
	if !ok {
		return id
	}
	return s.material(raw)
}

// paneModel is a pane or a bar as wide as its block.
func (s *session) paneModel(id uint16) (posedModel, bool) {
	from := s.model(id)
	if len(from.boxes) == 0 {
		return posedModel{}, false
	}
	// Its glass is that of the north side, and its rim that of the east one.
	faces := from.boxes[0].faces
	glass, rim := faces[sideNorth], faces[sideEast]
	for side := range faces {
		faces[side] = rim
	}
	faces[sideEast], faces[sideWest] = glass, glass
	b := newDrawBox(box{Min: [3]float64{7. / 16, 0, 0}, Max: [3]float64{9. / 16, 1, 1}}, faces)
	return posedBlock(&blockModel{boxes: []drawBox{b}}, mgl64.Scale3D(1./16, 1./16, 1./16)), true
}

// Around the letters of a hover text are five pixels, and its box stands this
// far from the cursor.
const (
	hoverRim  = 5
	hoverLeft = 10
	hoverUp   = 10
)

func drawHoverText(p *painter, it jsonui.Item) {
	text, _ := it.Prop("hover_text").(string)
	if text == "" || it.Alpha <= 0 {
		return
	}
	width := it.Number("hover_text_max_width", 0)
	if width <= 0 {
		width = -1
	}
	block := letterer{p.s}.Set(text, jsonui.Style{Scale: 1}, width, -1)
	set := block.Data.(setText)
	w, h := block.W-1+2*hoverRim, block.H-(lineHeight-glyphHeight)+2*hoverRim
	at := p.s.uiCursor()
	full := jsonui.Box{W: float64(p.im.Rect.Dx()) / p.scale, H: float64(p.im.Rect.Dy()) / p.scale}
	x, y := at[0]+hoverLeft, at[1]-hoverUp
	// It stays on the screen, on the other side of the cursor if it must.
	if x+w > full.W {
		x = max(0, at[0]-hoverLeft-w)
	}
	y = max(0, min(full.H-h, y))
	st := stamp{tint: [3]float64{1, 1, 1}, alpha: it.Alpha, clip: p.im.Rect}
	p.icon("textures/ui/purpleBorder", jsonui.Box{X: x, Y: y, W: w, H: h}, st)
	for i, line := range set.lines {
		p.a.write(line, math.Floor((x+hoverRim)*p.scale+.5), math.Floor((y+hoverRim+float64(i)*set.step)*p.scale+.5), p.scale, inkColor, p.tick, false, func(px, py int, c [3]uint8, share float64) {
			if image.Pt(px, py).In(p.im.Rect) {
				mix(p.im.Pix[p.im.PixOffset(px, py):], c, share*it.Alpha, false)
			}
		})
	}
}

// drawProgress draws how much is left of a tool, or how full a bundle is.
func drawProgress(p *painter, it jsonui.Item) {
	if !it.Flag("touch_progress_bar_visible", false) && !it.Flag("progress_bar_visible", false) {
		return
	}
	total, now := it.Number("progress_bar_total_amount", 0), it.Number("progress_bar_current_amount", 0)
	if total <= 0 {
		return
	}
	share := max(0, min(1, now/total))
	tint := [3]float64{1 - share, share, 0}
	if top := max(tint[0], tint[1]); top > 0 {
		tint[0], tint[1] = tint[0]/top, tint[1]/top
	}
	if own := it.Numbers("primary_color"); len(own) >= 3 {
		copy(tint[:], own[:3])
	}
	clip := p.area(it.Clip)
	back := it.Box
	back.W, back.H = back.W+1, back.H+1
	p.put(whitePixel, 0, 0, 1, 1, back, stamp{alpha: it.Alpha, clip: clip})
	front := it.Box
	front.W = math.Round(front.W * share)
	p.put(whitePixel, 0, 0, 1, 1, front, stamp{tint: tint, alpha: it.Alpha, clip: clip})
}

func drawGradient(p *painter, it jsonui.Item) {
	a, alphaA := tintOf(it.Control, "color1")
	b, alphaB := tintOf(it.Control, "color2")
	r := p.area(it.Box)
	in := r.Intersect(p.area(it.Clip)).Intersect(p.im.Rect)
	across := it.Text("gradient_direction") == "horizontal"
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			t := (float64(y-r.Min.Y) + .5) / float64(r.Dy())
			if across {
				t = (float64(x-r.Min.X) + .5) / float64(r.Dx())
			}
			var c [3]uint8
			for k := range 3 {
				c[k] = channel((a[k]+(b[k]-a[k])*t)*255 + .5)
			}
			mix(p.im.Pix[p.im.PixOffset(x, y):], c, (alphaA+(alphaB-alphaA)*t)*it.Alpha, false)
		}
	}
}

func drawLocatorBar(p *painter, it jsonui.Item) {
	white := [3]float64{1, 1, 1}
	st := stamp{tint: white, alpha: it.Alpha, clip: p.area(it.Clip)}
	p.icon("textures/ui/experiencebarempty", it.Box, st)
	for _, d := range p.s.waypointDots() {
		c := rgb8(d.color)
		st.tint = [3]float64{float64(c[0]) / 255, float64(c[1]) / 255, float64(c[2]) / 255}
		box := jsonui.Box{X: it.Box.X + it.Box.W/2 + d.at*(it.Box.W/2-3) - 2.5, Y: it.Box.Y, W: 5, H: 5}
		p.put(whitePixel, 0, 0, 1, 1, box, st)
	}
}
