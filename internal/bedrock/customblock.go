package bedrock

import (
	"math"
	"strconv"
	"strings"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// A custom block as the server describes it: properties that make its states,
// components, and permutations that change components where their condition holds.
type customBlock struct {
	name         string
	props        []blockProperty
	states       int
	components   map[string]any
	permutations []blockPermutation
	tags         []string
	looks        map[int]*blockLook
	problems     []string
}

type blockProperty struct {
	name   string
	values []any
}

type blockPermutation struct {
	when       *molang
	components map[string]any
}

// The states that the traits of a block add to it, by the name of the trait's switch.
var traitStates = map[string][]blockProperty{
	"cardinal_direction": {{"minecraft:cardinal_direction", []any{"south", "west", "north", "east"}}},
	"facing_direction":   {{"minecraft:facing_direction", []any{"down", "up", "north", "south", "west", "east"}}},
	"corner_and_cardinal_direction": {
		{"minecraft:cardinal_direction", []any{"south", "west", "north", "east"}},
		{"minecraft:corner", []any{"none", "inner_left", "inner_right", "outer_left", "outer_right"}}},
	"block_face":    {{"minecraft:block_face", []any{"down", "up", "north", "south", "west", "east"}}},
	"vertical_half": {{"minecraft:vertical_half", []any{"bottom", "top"}}},
	"cardinal_connections": {
		{"minecraft:connection_north", []any{uint8(0), uint8(1)}}, {"minecraft:connection_south", []any{uint8(0), uint8(1)}},
		{"minecraft:connection_west", []any{uint8(0), uint8(1)}}, {"minecraft:connection_east", []any{uint8(0), uint8(1)}}},
}

func newCustomBlock(e protocol.BlockEntry, problem func(string, ...any)) *customBlock {
	b := &customBlock{name: clip(e.Name, 512), states: 1, components: nbtMap(e.Properties["components"]), looks: map[int]*blockLook{}}
	b.tags = nbtStrings(e.Properties["blockTags"], 256)
	add := func(p blockProperty) {
		if p.name == "" || len(p.values) == 0 {
			return
		}
		for _, have := range b.props {
			if have.name == p.name {
				return
			}
		}
		if b.states*len(p.values) > maxBlockStates {
			problem("custom block %s: more than %d states", b.name, maxBlockStates)
			return
		}
		b.states *= len(p.values)
		b.props = append(b.props, p)
	}
	for _, raw := range nbtList(e.Properties["properties"]) {
		m := nbtMap(raw)
		p := blockProperty{name: nbtString(m["name"])}
		for _, v := range nbtList(m["enum"]) {
			if v, ok := propertyValue(v); ok {
				p.values = append(p.values, v)
			}
		}
		add(p)
	}
	for _, raw := range nbtList(e.Properties["traits"]) {
		trait := nbtMap(raw)
		enabled := nbtMap(trait["enabled_states"])
		for _, name := range []string{"cardinal_direction", "facing_direction", "corner_and_cardinal_direction", "block_face", "vertical_half", "cardinal_connections"} {
			if nbtBool(enabled[name], false) || nbtBool(enabled["minecraft:"+name], false) {
				for _, p := range traitStates[name] {
					add(p)
				}
			}
		}
	}
	for _, raw := range nbtList(e.Properties["permutations"]) {
		m := nbtMap(raw)
		when, err := parseMolang(nbtString(m["condition"]))
		if err != nil {
			problem("custom block %s: permutation: %v", b.name, err)
			continue
		}
		if len(b.permutations) < maxBlockStates {
			b.permutations = append(b.permutations, blockPermutation{when, nbtMap(m["components"])})
		}
	}
	return b
}

// States hold bytes, integers and strings. What else a server sends for one is
// turned into those, as the hash of a state depends on the type.
func propertyValue(v any) (any, bool) {
	switch x := v.(type) {
	case string:
		return clip(x, 1<<15), true
	case uint8, int32:
		return x, true
	case bool:
		if x {
			return uint8(1), true
		}
		return uint8(0), true
	}
	if f, ok := nbtNumber(v); ok && math.Abs(f) < math.MaxInt32 {
		return int32(f), true
	}
	return nil, false
}

// properties are those of one state. The property listed first varies fastest.
func (b *customBlock) properties(index int) map[string]any {
	out := make(map[string]any, len(b.props))
	for _, p := range b.props {
		out[p.name] = p.values[index%len(p.values)]
		index /= len(p.values)
	}
	return out
}

// find is the state with these properties; one that is missing has its first value.
func (b *customBlock) find(props map[string]any) int {
	index, stride := 0, 1
	for _, p := range b.props {
		for i, v := range p.values {
			if v == props[p.name] {
				index += i * stride
				break
			}
		}
		stride *= len(p.values)
	}
	return index
}

// The host of a permutation's condition.
type stateHost map[string]any

func (h stateHost) query(name string, args []value) value {
	if len(args) == 0 {
		return value{}
	}
	v, ok := h[args[0].s]
	switch name {
	case "has_block_state", "has_block_property":
		return boolean(ok)
	case "block_state", "block_property":
		if s, isText := v.(string); isText {
			return text(s)
		}
		f, _ := nbtNumber(v)
		return num(f)
	}
	return value{}
}
func (stateHost) resource(string, string) value { return value{} }
func (stateHost) array(string, value) value     { return value{} }

// blockLook is everything about one state that the client shows or collides
// with, after its permutations.
type blockLook struct {
	geometry   string
	visibility map[string]*molang
	uvLock     bool
	uvLockOnly map[string]bool
	materials  map[string]blockMaterial
	mappings   map[string]string
	transform  mgl64.Mat4
	turned     bool
	light      int
	dampening  int
	collision  []box
	selection  []box
	display    string
	seconds    float64
	friction   float64
	mapColor   string
	components map[string]any
}

type blockMaterial struct {
	Texture   string  `json:"texture"`
	Method    string  `json:"render_method"`
	Dimming   bool    `json:"face_dimming"`
	Occlusion float64 `json:"ambient_occlusion"`
	Tint      string  `json:"tint_method"`
	Isotropic bool    `json:"isotropic"`
}

// A box in blocks, from the block's lowest corner.
type box struct{ Min, Max [3]float64 }

var unitBox = box{Max: [3]float64{1, 1, 1}}

func (b *customBlock) look(index int) *blockLook {
	if l := b.looks[index]; l != nil {
		return l
	}
	merged := make(map[string]any, len(b.components))
	for k, v := range b.components {
		merged[k] = v
	}
	host := stateHost(b.properties(index))
	for _, p := range b.permutations {
		if p.when.eval(&scope{host: host, variables: map[string]value{}}).truth() {
			for k, v := range p.components {
				merged[k] = v
			}
		}
	}
	l := newBlockLook(merged)
	b.looks[index] = l
	return l
}

func newBlockLook(c map[string]any) *blockLook {
	l := &blockLook{components: c, materials: map[string]blockMaterial{}, mappings: map[string]string{}, transform: mgl64.Ident4(),
		dampening: 15, collision: []box{unitBox}, selection: []box{unitBox}, friction: .6}
	if g, ok := c["minecraft:geometry"].(string); ok {
		l.geometry = clip(g, 512)
	} else {
		g := nbtMap(c["minecraft:geometry"])
		l.geometry = nbtString(g["identifier"])
		l.visibility = map[string]*molang{}
		for bone, v := range nbtMap(g["bone_visibility"]) {
			if src, ok := v.(string); ok {
				if m, err := parseMolang(src); err == nil {
					l.visibility[strings.ToLower(bone)] = m
				}
			} else {
				l.visibility[strings.ToLower(bone)] = mustMolang(strconv.Itoa(nbtInt(v, 1)))
			}
		}
		if list := nbtStrings(g["uv_lock"], 512); len(list) > 0 {
			l.uvLockOnly = map[string]bool{}
			for _, bone := range list {
				l.uvLockOnly[strings.ToLower(bone)] = true
			}
		} else {
			l.uvLock = nbtBool(g["uv_lock"], false)
		}
	}
	instances := nbtMap(c["minecraft:material_instances"])
	for from, to := range nbtMap(instances["mappings"]) {
		l.mappings[from] = nbtString(to)
	}
	materials := nbtMap(instances["materials"])
	if materials == nil {
		materials = instances
	}
	for name, raw := range materials {
		if m := nbtMap(raw); m != nil && len(l.materials) < 256 {
			l.materials[name] = parseMaterial(m)
		}
	}
	l.parseTransform(nbtMap(c["minecraft:transformation"]))
	l.light = max(0, min(15, componentInt(c["minecraft:light_emission"], "emission", 0)))
	l.dampening = max(0, min(15, componentInt(c["minecraft:light_dampening"], "lightLevel", 15)))
	l.collision = parseBoxes(c["minecraft:collision_box"], 24)
	l.selection = parseBoxes(c["minecraft:selection_box"], 16)
	l.display = nbtString(component(c["minecraft:display_name"], "value"))
	l.seconds = nbtFloat(component(c["minecraft:destructible_by_mining"], "value"), 0)
	l.friction = nbtFloat(component(c["minecraft:friction"], "value"), .6)
	l.mapColor = nbtString(component(c["minecraft:map_color"], "value"))
	return l
}

// A component is a compound with one value, or that value itself.
func component(v any, key string) any {
	if m := nbtMap(v); m != nil {
		return m[key]
	}
	return v
}

func componentInt(v any, key string, fallback int) int { return nbtInt(component(v, key), fallback) }

// Servers send the switches of a material either by name or packed into a byte.
// Its lowest bit is face dimming. No documentation names the others; the
// second is taken for isotropic, as every vanilla block has it off.
const (
	packedDimming   = 1 << 0
	packedIsotropic = 1 << 1
)

func parseMaterial(m map[string]any) blockMaterial {
	out := blockMaterial{Texture: nbtString(m["texture"]), Method: nbtString(m["render_method"]), Tint: nbtString(m["tint_method"])}
	if out.Method == "" {
		out.Method = "opaque"
	}
	packed := nbtInt(m["packed_bools"], packedDimming)
	out.Dimming = nbtBool(m["face_dimming"], packed&packedDimming != 0)
	out.Isotropic = nbtBool(m["isotropic"], packed&packedIsotropic != 0)
	// By default only what has no see-through pixels gets contact shadows.
	occlusion := 1.0
	if out.Method == "blend" || strings.HasPrefix(out.Method, "alpha_test") {
		occlusion = 0
	}
	out.Occlusion = max(0, min(10, nbtFloat(m["ambient_occlusion"], occlusion)))
	return out
}

func (l *blockLook) parseTransform(t map[string]any) {
	if t == nil {
		return
	}
	get := func(keys [3]string, fallback float64) mgl64.Vec3 {
		var v mgl64.Vec3
		for i, k := range keys {
			v[i] = nbtFloat(t[k], fallback)
		}
		return v
	}
	turn := get([3]string{"RX", "RY", "RZ"}, 0)
	turnAt := get([3]string{"RXP", "RYP", "RZP"}, 0)
	scale := get([3]string{"SX", "SY", "SZ"}, 1)
	scaleAt := get([3]string{"SXP", "SYP", "SZP"}, 0)
	move := get([3]string{"TX", "TY", "TZ"}, 0)
	for i := range 3 {
		scale[i] = max(-16, min(16, scale[i]))
		move[i] = max(-16, min(16, move[i]))
		turnAt[i], scaleAt[i] = max(-16, min(16, turnAt[i])), max(-16, min(16, scaleAt[i]))
	}
	l.turned = turn != (mgl64.Vec3{})
	l.transform = mgl64.Translate3D(move[0], move[1], move[2]).
		Mul4(around(turnAt, rotation(turn.Mul(90)))).
		Mul4(around(scaleAt, mgl64.Scale3D(scale[0], scale[1], scale[2])))
}

// Boxes come as an origin around the block's centre and a size, or as a list of
// corners from the block's lowest corner, both in sixteenths.
func parseBoxes(v any, height float64) []box {
	if v == nil {
		return []box{unitBox}
	}
	m := nbtMap(v)
	if m == nil {
		if nbtBool(v, true) {
			return []box{unitBox}
		}
		return nil
	}
	if !nbtBool(m["enabled"], true) {
		return nil
	}
	limit := [3]float64{16, height, 16}
	build := func(lo, hi [3]float64) box {
		var b box
		for i := range 3 {
			b.Min[i] = max(0, min(limit[i], lo[i])) / 16
			b.Max[i] = max(0, min(limit[i], hi[i])) / 16
		}
		return b
	}
	var out []box
	for _, raw := range nbtList(m["boxes"]) {
		c := nbtMap(raw)
		if c != nil && len(out) < 64 {
			out = append(out, build([3]float64{nbtFloat(c["minX"], 0), nbtFloat(c["minY"], 0), nbtFloat(c["minZ"], 0)},
				[3]float64{nbtFloat(c["maxX"], 16), nbtFloat(c["maxY"], 16), nbtFloat(c["maxZ"], 16)}))
		}
	}
	if out != nil {
		return out
	}
	origin := nbtVec(m["origin"], [3]float64{-8, 0, -8})
	size := nbtVec(m["size"], [3]float64{16, 16, 16})
	lo := [3]float64{origin[0] + 8, origin[1], origin[2] + 8}
	return []box{build(lo, [3]float64{lo[0] + size[0], lo[1] + size[1], lo[2] + size[2]})}
}

// fullCube tells a block that is drawn as a plain cube from one with a model.
func (l *blockLook) fullCube() bool {
	switch l.geometry {
	case "", "minecraft:geometry.full_block", "geometry.full_block":
		return l.transform == mgl64.Ident4() || !l.hasOffset()
	}
	return false
}

// A cube that only turns by quarters is still a cube.
func (l *blockLook) hasOffset() bool {
	center := l.transform.Mul4x1(mgl64.Vec4{0, 0, 0, 1}).Vec3()
	size := l.transform.Mul4x1(mgl64.Vec4{1, 1, 1, 0}).Vec3()
	return center.Len() > 1e-6 || math.Abs(math.Abs(size[0])-1) > 1e-6 || math.Abs(math.Abs(size[1])-1) > 1e-6 || math.Abs(math.Abs(size[2])-1) > 1e-6
}

func (l *blockLook) material(names ...string) (blockMaterial, bool) {
	for _, name := range append(names, "*") {
		if name == "" {
			continue
		}
		if to, ok := l.mappings[name]; ok {
			name = to
		}
		if m, ok := l.materials[name]; ok {
			return m, true
		}
	}
	return blockMaterial{Method: "opaque", Dimming: true, Occlusion: 1}, false
}

func (b *customBlock) describe(index int) object {
	l := b.look(index)
	budget := 1024
	return object{"name": b.name, "states": b.states, "properties": b.properties(index), "geometry": l.geometry, "materials": l.materials,
		"light_emission": l.light, "light_dampening": l.dampening, "collision_boxes": l.collision, "selection_boxes": l.selection,
		"display_name": l.display, "destroy_seconds": l.seconds, "friction": l.friction, "map_color": l.mapColor, "tags": b.tags,
		"components": plain(l.components, &budget)}
}
