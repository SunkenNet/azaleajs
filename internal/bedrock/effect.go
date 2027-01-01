package bedrock

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// A particle effect of a resource pack (particles/*.json, format 1.10.0),
// compiled once. Every field of the format has a place here; a file with
// something else in it says so instead of being drawn wrong.
type effect struct {
	id, material, texture string
	// missing are events that it uses and does not define. Nothing happens for them.
	missing               []string
	curves                []curve
	events                map[string]*effectEvent
	start, update         *molang
	local                 struct{ Position, Rotation, Velocity bool }
	rate                  rateKind
	count, perSecond, cap *molang
	lifetime              lifetimeKind
	active, sleep         *molang
	while, until          *molang
	emitterEvents         triggers
	travel                []distanceEvent
	travelLoop            []distanceEvent
	shape                 emitterShape
	speed                 *molang
	velocity              *[3]*molang
	spin, spinRate        *molang
	particleUpdate        *molang
	particleRender        *molang
	dynamic               *dynamicMotion
	parametric            *parametricMotion
	collision             *collisionMotion
	maxLife, expire       *molang
	particleEvents        triggers
	killPlane             *[4]float64
	expireIn, expireOut   map[string]bool
	billboard             *billboard
	tint                  effectTint
	lit                   bool
}

type rateKind uint8

const (
	rateInstant rateKind = iota
	rateSteady
	rateManual
)

type lifetimeKind uint8

const (
	lifetimeOnce lifetimeKind = iota
	lifetimeLooping
	lifetimeExpression
)

type triggers struct {
	create, expire []string
	timeline       []timedEvent
}

type timedEvent struct {
	at     float64
	events []string
}

type distanceEvent struct {
	every  float64
	events []string
}

type emitterShape struct {
	kind      string
	offset    [3]*molang
	radius    *molang
	half      [3]*molang
	normal    [3]*molang
	surface   bool
	inwards   bool
	direction *[3]*molang
}

type dynamicMotion struct {
	acceleration              [3]*molang
	drag, spinAccel, spinDrag *molang
}

type parametricMotion struct {
	position  [3]*molang
	direction *[3]*molang
	rotation  *molang
}

type collisionMotion struct {
	enabled *molang
	drag    float64
	bounce  float64
	radius  float64
	expire  bool
	events  []contactEvent
}

type contactEvent struct {
	event string
	speed float64
}

type billboard struct {
	size      [2]*molang
	facing    string
	direction *[3]*molang
	threshold float64
	width     float64
	height    float64
	uv, span  [2]*molang
	flip      *flipbookUV
}

type flipbookUV struct {
	size, step [2]float64
	fps        float64
	frames     *molang
	stretch    bool
	loop       bool
}

type effectTint struct {
	stops []tintStop
	input *molang
}

type tintStop struct {
	at    float64
	color [4]*molang
}

// The billboards of the format, with how each is turned.
var facingModes = map[string]bool{"rotate_xyz": true, "rotate_y": true, "lookat_xyz": true, "lookat_y": true, "lookat_direction": true,
	"direction_x": true, "direction_y": true, "direction_z": true, "emitter_transform_xy": true, "emitter_transform_xz": true, "emitter_transform_yz": true}

type curve struct {
	name  string
	kind  string
	input *molang
	span  *molang
	nodes []*molang
	chain []chainNode
}

type chainNode struct {
	at                                 float64
	left, right, leftSlope, rightSlope *molang
}

type effectEvent struct {
	sequence  []*effectEvent
	randomize []weightedEvent
	effect    string
	kind      string
	before    *molang
	sound     string
	script    *molang
	log       string
}

type weightedEvent struct {
	weight float64
	event  *effectEvent
}

// effectReader collects the first mistake of a file with where it is.
type effectReader struct{ err error }

func (r *effectReader) fail(where, format string, args ...any) {
	if r.err == nil {
		r.err = fmt.Errorf("%s: %s", where, fmt.Sprintf(format, args...))
	}
}

func (r *effectReader) decode(where string, raw json.RawMessage, v any) {
	if len(raw) == 0 || r.err != nil {
		return
	}
	if err := json.Unmarshal(raw, v); err != nil {
		r.fail(where, "%v", err)
	}
}

func (r *effectReader) expr(where string, raw json.RawMessage) *molang {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	m, err := compileField(raw)
	if err != nil {
		r.fail(where, "%v", err)
	}
	return m
}

func (r *effectReader) triple(where string, raw json.RawMessage) (out [3]*molang) {
	if len(raw) == 0 {
		return out
	}
	out, err := parseTriple(raw)
	if err != nil {
		r.fail(where, "%v", err)
	}
	return out
}

func (r *effectReader) optionalTriple(where string, raw json.RawMessage) *[3]*molang {
	if len(raw) == 0 {
		return nil
	}
	out := r.triple(where, raw)
	return &out
}

func (r *effectReader) pair(where string, raw json.RawMessage) (out [2]*molang) {
	var list []json.RawMessage
	if r.decode(where, raw, &list); len(list) == 0 {
		return out
	}
	if len(list) != 2 {
		r.fail(where, "expected two values, got %d", len(list))
		return out
	}
	return [2]*molang{r.expr(where, list[0]), r.expr(where, list[1])}
}

func (r *effectReader) names(where string, raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{strings.ToLower(one)}
	}
	var list []string
	r.decode(where, raw, &list)
	for i := range list {
		list[i] = strings.ToLower(list[i])
	}
	return list
}

func (r *effectReader) timeline(where string, raw map[string]json.RawMessage) []timedEvent {
	var out []timedEvent
	for at, names := range raw {
		t, err := strconv.ParseFloat(at, 64)
		if err != nil || t < 0 || t > 1e6 {
			r.fail(where, "bad time %q", at)
			continue
		}
		out = append(out, timedEvent{t, r.names(where, names)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at < out[j].at })
	return out
}

const (
	maxEffects      = 1 << 13
	maxEffectEvents = 256
	maxCurveNodes   = 256
)

var errNotAnEffect = errors.New("no particle_effect in the file")

// parseEffect reads one file. The identifier comes back even when the rest
// cannot be read, so that a use of the effect can say why it is not drawn.
func parseEffect(data []byte) (string, *effect, error) {
	var file struct {
		Particle *struct {
			Description struct {
				Identifier string
				Basic      struct{ Material, Texture string } `json:"basic_render_parameters"`
			}
			Curves     map[string]json.RawMessage
			Events     map[string]json.RawMessage
			Components map[string]json.RawMessage
		} `json:"particle_effect"`
	}
	if err := decodeJSON(data, &file); err != nil {
		return "", nil, err
	}
	if file.Particle == nil {
		return "", nil, errNotAnEffect
	}
	p := file.Particle
	id := strings.ToLower(p.Description.Identifier)
	if id == "" {
		return "", nil, errors.New("a particle effect without an identifier")
	}
	e := &effect{id: id, material: strings.ToLower(p.Description.Basic.Material), texture: p.Description.Basic.Texture, events: map[string]*effectEvent{}}
	r := &effectReader{}
	switch e.material {
	case "particles_alpha", "particles_blend", "particles_add", "particles_opaque":
	case "":
		e.material = "particles_alpha"
	default:
		r.fail("material", "unknown material %q", e.material)
	}
	for _, name := range slices.Sorted(maps.Keys(p.Curves)) {
		e.curves = append(e.curves, r.curve(name, p.Curves[name]))
	}
	if len(p.Events) > maxEffectEvents {
		r.fail("events", "more than %d", maxEffectEvents)
	}
	for name, raw := range p.Events {
		e.events[strings.ToLower(name)] = r.event("event "+name, raw, 0)
	}
	for _, name := range slices.Sorted(maps.Keys(p.Components)) {
		e.component(r, shortName(name), p.Components[name])
	}
	e.checkEvents(r)
	if e.billboard == nil {
		r.fail("minecraft:particle_appearance_billboard", "missing, so nothing would be drawn")
	}
	return id, e, r.err
}

func (e *effect) component(r *effectReader, name string, raw json.RawMessage) {
	where := "minecraft:" + name
	var c map[string]json.RawMessage
	object := func() map[string]json.RawMessage {
		if c == nil {
			r.decode(where, raw, &c)
			if c == nil {
				c = map[string]json.RawMessage{}
			}
		}
		return c
	}
	expr := func(field string) *molang { return r.expr(where+" "+field, object()[field]) }
	flag := func(field string) bool {
		var on bool
		r.decode(where+" "+field, object()[field], &on)
		return on
	}
	number := func(field string, fallback float64) float64 {
		out := fallback
		r.decode(where+" "+field, object()[field], &out)
		return out
	}
	switch name {
	case "emitter_initialization":
		e.start, e.update = expr("creation_expression"), expr("per_update_expression")
	case "emitter_local_space":
		e.local.Position, e.local.Rotation, e.local.Velocity = flag("position"), flag("rotation"), flag("velocity")
		if e.local.Rotation && !e.local.Position {
			r.fail(where, "rotation needs position")
		}
	case "emitter_rate_instant":
		e.rate, e.count = rateInstant, expr("num_particles")
	case "emitter_rate_steady":
		e.rate, e.perSecond, e.cap = rateSteady, expr("spawn_rate"), expr("max_particles")
	case "emitter_rate_manual":
		e.rate, e.cap = rateManual, expr("max_particles")
	case "emitter_lifetime_once":
		e.lifetime, e.active = lifetimeOnce, expr("active_time")
	case "emitter_lifetime_looping":
		e.lifetime, e.active, e.sleep = lifetimeLooping, expr("active_time"), expr("sleep_time")
	case "emitter_lifetime_expression":
		e.lifetime, e.while, e.until = lifetimeExpression, expr("activation_expression"), expr("expiration_expression")
	case "emitter_lifetime_events":
		e.emitterEvents = r.triggers(where, object())
		e.travel = r.distances(where, object()["travel_distance_events"])
		e.travelLoop = r.loopDistances(where, object()["looping_travel_distance_events"])
	case "emitter_shape_point", "emitter_shape_custom", "emitter_shape_sphere", "emitter_shape_box", "emitter_shape_disc", "emitter_shape_entity_aabb":
		e.shape = r.shape(where, strings.TrimPrefix(name, "emitter_shape_"), object())
	case "particle_initial_speed":
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) == nil {
			e.velocity = r.optionalTriple(where, raw)
		} else {
			e.speed = r.expr(where, raw)
		}
	case "particle_initial_spin":
		e.spin, e.spinRate = expr("rotation"), expr("rotation_rate")
	case "particle_initialization":
		e.particleUpdate, e.particleRender = expr("per_update_expression"), expr("per_render_expression")
	case "particle_motion_dynamic":
		e.dynamic = &dynamicMotion{r.triple(where, object()["linear_acceleration"]), expr("linear_drag_coefficient"),
			expr("rotation_acceleration"), expr("rotation_drag_coefficient")}
	case "particle_motion_parametric":
		e.parametric = &parametricMotion{r.triple(where, object()["relative_position"]), r.optionalTriple(where, object()["direction"]), expr("rotation")}
	case "particle_motion_collision":
		e.collision = &collisionMotion{enabled: expr("enabled"), drag: number("collision_drag", 0), bounce: number("coefficient_of_restitution", 0),
			radius: max(0, min(.5, number("collision_radius", 0))), expire: flag("expire_on_contact"), events: r.contacts(where, object()["events"])}
	case "particle_lifetime_expression":
		e.maxLife, e.expire = expr("max_lifetime"), expr("expiration_expression")
	case "particle_lifetime_events":
		e.particleEvents = r.triggers(where, object())
	case "particle_kill_plane", "particle_lifetime_kill_plane":
		var plane [4]float64
		var list []float64
		if r.decode(where, raw, &list); len(list) != 4 {
			r.fail(where, "expected four numbers, got %d", len(list))
			return
		}
		copy(plane[:], list)
		e.killPlane = &plane
	case "particle_expire_if_in_blocks":
		e.expireIn = r.blockSet(where, raw)
	case "particle_expire_if_not_in_blocks":
		e.expireOut = r.blockSet(where, raw)
	case "particle_appearance_billboard":
		e.billboard = r.billboard(where, object())
	case "particle_appearance_tinting":
		e.tint = r.tint(where, object()["color"])
	case "particle_appearance_lighting":
		e.lit = true
	default:
		r.fail(where, "unknown component")
	}
}

func (r *effectReader) triggers(where string, c map[string]json.RawMessage) triggers {
	var line map[string]json.RawMessage
	r.decode(where+" timeline", c["timeline"], &line)
	return triggers{r.names(where, c["creation_event"]), r.names(where, c["expiration_event"]), r.timeline(where+" timeline", line)}
}

func (r *effectReader) distances(where string, raw json.RawMessage) []distanceEvent {
	var byDistance map[string]json.RawMessage
	r.decode(where, raw, &byDistance)
	var out []distanceEvent
	for _, t := range r.timeline(where+" travel_distance_events", byDistance) {
		out = append(out, distanceEvent{t.at, t.events})
	}
	return out
}

func (r *effectReader) loopDistances(where string, raw json.RawMessage) []distanceEvent {
	if len(raw) == 0 {
		return nil
	}
	var out []distanceEvent
	for _, item := range oneOrMany(raw) {
		var d struct {
			Distance float64
			Effects  json.RawMessage
		}
		r.decode(where, item, &d)
		if d.Distance <= 0 {
			r.fail(where, "looping_travel_distance_events needs a positive distance")
			continue
		}
		out = append(out, distanceEvent{d.Distance, r.names(where, d.Effects)})
	}
	return out
}

func (r *effectReader) shape(where, kind string, c map[string]json.RawMessage) emitterShape {
	s := emitterShape{kind: kind, offset: r.triple(where+" offset", c["offset"]), radius: r.expr(where+" radius", c["radius"]),
		half: r.triple(where+" half_dimensions", c["half_dimensions"])}
	r.decode(where+" surface_only", c["surface_only"], &s.surface)
	if raw := c["plane_normal"]; len(raw) > 0 {
		var axis string
		if json.Unmarshal(raw, &axis) == nil {
			at := strings.Index("xyz", strings.ToLower(axis))
			if at < 0 || len(axis) != 1 {
				r.fail(where, "unknown plane_normal %q", axis)
				return s
			}
			for i := range s.normal {
				s.normal[i] = mustMolang("0")
			}
			s.normal[at] = mustMolang("1")
		} else {
			s.normal = r.triple(where+" plane_normal", raw)
		}
	}
	if raw := c["direction"]; len(raw) > 0 {
		var name string
		if json.Unmarshal(raw, &name) == nil {
			switch strings.ToLower(name) {
			case "inwards":
				s.inwards = true
			case "outwards":
			default:
				r.fail(where, "unknown direction %q", name)
			}
		} else {
			s.direction = r.optionalTriple(where+" direction", raw)
		}
	}
	return s
}

func (r *effectReader) contacts(where string, raw json.RawMessage) []contactEvent {
	if len(raw) == 0 {
		return nil
	}
	var out []contactEvent
	for _, item := range oneOrMany(raw) {
		c := struct {
			Event string
			Speed float64 `json:"min_speed"`
		}{Speed: 2}
		r.decode(where+" events", item, &c)
		out = append(out, contactEvent{strings.ToLower(c.Event), c.Speed})
	}
	return out
}

func (r *effectReader) blockSet(where string, raw json.RawMessage) map[string]bool {
	var list []string
	r.decode(where, raw, &list)
	out := make(map[string]bool, len(list))
	for _, name := range list {
		out[shortName(name)] = true
	}
	return out
}

func (r *effectReader) billboard(where string, c map[string]json.RawMessage) *billboard {
	b := &billboard{size: r.pair(where+" size", c["size"]), facing: "rotate_xyz", threshold: .01, width: 1, height: 1}
	for _, field := range []string{"facing_camera_mode", "face_camera_mode"} {
		r.decode(where, c[field], &b.facing)
	}
	if !facingModes[b.facing] {
		r.fail(where, "unknown facing_camera_mode %q", b.facing)
	}
	var d struct {
		Mode      string
		Threshold *float64        `json:"min_speed_threshold"`
		Custom    json.RawMessage `json:"custom_direction"`
		Direction json.RawMessage
	}
	r.decode(where+" direction", c["direction"], &d)
	switch d.Mode {
	case "", "derive_from_velocity":
		if d.Threshold != nil {
			b.threshold = *d.Threshold
		}
	case "custom_direction", "custom":
		if len(d.Custom) == 0 {
			d.Custom = d.Direction
		}
		if b.direction = r.optionalTriple(where+" custom_direction", d.Custom); b.direction == nil {
			r.fail(where, "custom_direction is missing")
		}
	default:
		r.fail(where, "unknown direction mode %q", d.Mode)
	}
	var uv map[string]json.RawMessage
	r.decode(where+" uv", c["uv"], &uv)
	for field, size := range map[string]*float64{"texture_width": &b.width, "texture_height": &b.height, "texturewidth": &b.width, "textureheight": &b.height} {
		r.decode(where+" "+field, uv[field], size)
	}
	if b.width <= 0 || b.height <= 0 {
		r.fail(where, "texture_width and texture_height must be positive")
	}
	b.uv, b.span = r.pair(where+" uv", uv["uv"]), r.pair(where+" uv_size", uv["uv_size"])
	if raw := uv["flipbook"]; len(raw) > 0 {
		var f struct {
			Base    json.RawMessage `json:"base_UV"`
			Size    [2]float64      `json:"size_UV"`
			Step    [2]float64      `json:"step_UV"`
			FPS     float64         `json:"frames_per_second"`
			Max     json.RawMessage `json:"max_frame"`
			Stretch bool            `json:"stretch_to_lifetime"`
			Loop    bool
		}
		r.decode(where+" flipbook", raw, &f)
		b.uv = r.pair(where+" base_UV", f.Base)
		b.flip = &flipbookUV{f.Size, f.Step, f.FPS, r.expr(where+" max_frame", f.Max), f.Stretch, f.Loop}
	}
	return b
}

// A colour is a list of channels, a hex string with the alpha first, or a
// gradient of those.
func (r *effectReader) color(where string, raw json.RawMessage) (out [4]*molang) {
	var hex string
	if json.Unmarshal(raw, &hex) == nil {
		digits := strings.TrimPrefix(hex, "#")
		n, err := strconv.ParseUint(digits, 16, 32)
		if err != nil || len(digits) != 6 && len(digits) != 8 {
			r.fail(where, "bad colour %q", hex)
			return out
		}
		if len(digits) == 6 {
			n |= 0xff000000
		}
		for i, shift := range []int{16, 8, 0, 24} {
			out[i] = mustMolang(formatNumber(float64(n>>shift&255) / 255))
		}
		return out
	}
	var list []json.RawMessage
	if r.decode(where, raw, &list); r.err != nil {
		return out
	}
	if len(list) != 3 && len(list) != 4 {
		r.fail(where, "expected three or four channels, got %d", len(list))
		return out
	}
	for i, item := range list {
		out[i] = r.expr(where, item)
	}
	return out
}

func (r *effectReader) tint(where string, raw json.RawMessage) effectTint {
	var g struct {
		Gradient    json.RawMessage
		Interpolant json.RawMessage
	}
	if len(raw) == 0 {
		return effectTint{}
	}
	if json.Unmarshal(raw, &g) != nil || g.Gradient == nil {
		return effectTint{stops: []tintStop{{0, r.color(where, raw)}}}
	}
	t := effectTint{input: r.expr(where+" interpolant", g.Interpolant)}
	var list []json.RawMessage
	if json.Unmarshal(g.Gradient, &list) == nil {
		for i, c := range list {
			t.stops = append(t.stops, tintStop{float64(i) / float64(max(1, len(list)-1)), r.color(where, c)})
		}
	} else {
		var stops map[string]json.RawMessage
		r.decode(where+" gradient", g.Gradient, &stops)
		for at, c := range stops {
			f, err := strconv.ParseFloat(at, 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				r.fail(where, "bad gradient stop %q", at)
				continue
			}
			t.stops = append(t.stops, tintStop{f, r.color(where, c)})
		}
		sort.Slice(t.stops, func(i, j int) bool { return t.stops[i].at < t.stops[j].at })
	}
	if len(t.stops) == 0 || len(t.stops) > maxCurveNodes {
		r.fail(where, "a gradient needs 1 to %d colours", maxCurveNodes)
	}
	return t
}

func (r *effectReader) curve(name string, raw json.RawMessage) curve {
	where := "curve " + name
	var def struct {
		Type  string
		Input json.RawMessage
		Range json.RawMessage `json:"horizontal_range"`
		Nodes json.RawMessage
	}
	r.decode(where, raw, &def)
	ns, field, ok := strings.Cut(strings.ToLower(name), ".")
	if !ok || ns != "variable" && ns != "v" {
		r.fail(where, "the name of a curve starts with variable.")
	}
	c := curve{name: field, kind: def.Type, input: r.expr(where+" input", def.Input), span: r.expr(where+" horizontal_range", def.Range)}
	if c.kind == "" {
		c.kind = "linear"
	}
	if c.kind == "bezier_chain" {
		c.chain = r.chain(where, def.Nodes)
		return c
	}
	var nodes []json.RawMessage
	r.decode(where+" nodes", def.Nodes, &nodes)
	if len(nodes) > maxCurveNodes {
		r.fail(where, "more than %d nodes", maxCurveNodes)
		return c
	}
	for _, n := range nodes {
		c.nodes = append(c.nodes, r.expr(where+" nodes", n))
	}
	switch c.kind {
	case "linear":
		if len(nodes) < 1 {
			r.fail(where, "needs nodes")
		}
	case "bezier":
		if len(nodes) != 4 {
			r.fail(where, "a bezier has four nodes, got %d", len(nodes))
		}
	case "catmull_rom":
		if len(nodes) < 4 {
			r.fail(where, "a catmull_rom has at least four nodes, got %d", len(nodes))
		}
	default:
		r.fail(where, "unknown type %q", c.kind)
	}
	return c
}

func (r *effectReader) chain(where string, raw json.RawMessage) []chainNode {
	var nodes map[string]map[string]json.RawMessage
	r.decode(where+" nodes", raw, &nodes)
	if len(nodes) < 1 || len(nodes) > maxCurveNodes {
		r.fail(where, "a bezier_chain has 1 to %d nodes, got %d", maxCurveNodes, len(nodes))
		return nil
	}
	var out []chainNode
	for at, n := range nodes {
		f, err := strconv.ParseFloat(at, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			r.fail(where, "bad node position %q", at)
			continue
		}
		either := func(side, both string) *molang {
			if v, ok := n[side]; ok {
				return r.expr(where+" "+side, v)
			}
			return r.expr(where+" "+both, n[both])
		}
		out = append(out, chainNode{f, either("left_value", "value"), either("right_value", "value"), either("left_slope", "slope"), either("right_slope", "slope")})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at < out[j].at })
	return out
}

const maxEventDepth = 8

func (r *effectReader) event(where string, raw json.RawMessage, depth int) *effectEvent {
	e := &effectEvent{}
	if depth > maxEventDepth {
		r.fail(where, "nested more than %d deep", maxEventDepth)
		return e
	}
	var c map[string]json.RawMessage
	r.decode(where, raw, &c)
	for field, value := range c {
		switch field {
		case "sequence":
			var list []json.RawMessage
			r.decode(where+" sequence", value, &list)
			for _, item := range list[:min(len(list), 64)] {
				e.sequence = append(e.sequence, r.event(where, item, depth+1))
			}
		case "randomize":
			var list []json.RawMessage
			r.decode(where+" randomize", value, &list)
			for _, item := range list[:min(len(list), 64)] {
				w := struct{ Weight float64 }{1}
				r.decode(where+" randomize", item, &w)
				e.randomize = append(e.randomize, weightedEvent{max(0, w.Weight), r.event(where, item, depth+1)})
			}
		case "particle_effect":
			var p struct {
				Effect string
				Type   string
				Before json.RawMessage `json:"pre_effect_expression"`
			}
			r.decode(where+" particle_effect", value, &p)
			e.effect, e.kind, e.before = strings.ToLower(p.Effect), p.Type, r.expr(where+" pre_effect_expression", p.Before)
			if e.kind == "" {
				e.kind = "emitter"
			}
			switch e.kind {
			case "emitter", "emitter_bound", "particle", "particle_with_velocity":
			default:
				r.fail(where, "unknown particle_effect type %q", e.kind)
			}
			if e.effect == "" {
				r.fail(where, "particle_effect without an effect")
			}
		case "sound_effect":
			var s struct {
				Name string `json:"event_name"`
			}
			r.decode(where+" sound_effect", value, &s)
			e.sound = s.Name
		case "expression":
			e.script = r.expr(where+" expression", value)
		case "log":
			r.decode(where+" log", value, &e.log)
		case "weight":
		default:
			r.fail(where, "unknown event node %q", field)
		}
	}
	return e
}

// checkEvents finds triggers of events that the file does not have.
func (e *effect) checkEvents(r *effectReader) {
	check := func(names []string) {
		for _, name := range names {
			if e.events[name] == nil {
				e.missing = append(e.missing, name)
			}
		}
	}
	for _, t := range []triggers{e.emitterEvents, e.particleEvents} {
		check(t.create)
		check(t.expire)
		for _, at := range t.timeline {
			check(at.events)
		}
	}
	for _, d := range append(slices.Clone(e.travel), e.travelLoop...) {
		check(d.events)
	}
	if e.collision != nil {
		for _, c := range e.collision.events {
			check([]string{c.event})
		}
	}
}

func orNumber(m *molang, s *scope, fallback float64) float64 {
	if m == nil {
		return fallback
	}
	return finite(m.number(s))
}

func evalTriple(m [3]*molang, s *scope) (out [3]float64) {
	for i, f := range m {
		out[i] = orNumber(f, s, 0)
	}
	return out
}

func (c *curve) value(s *scope) float64 {
	x := orNumber(c.input, s, 0)
	if c.kind == "bezier_chain" {
		return c.chained(x, s)
	}
	span := orNumber(c.span, s, 1)
	t := 0.0
	if span != 0 {
		t = max(0, min(1, x/span))
	}
	at := func(i int) float64 { return orNumber(c.nodes[i], s, 0) }
	switch c.kind {
	case "bezier":
		u := 1 - t
		return u*u*u*at(0) + 3*u*u*t*at(1) + 3*u*t*t*at(2) + t*t*t*at(3)
	case "catmull_rom":
		// The first and last node only shape the slope beside them.
		segments := len(c.nodes) - 3
		f := t * float64(segments)
		i := min(int(f), segments-1)
		return catmullRom(at(i), at(i+1), at(i+2), at(i+3), f-float64(i))
	}
	if len(c.nodes) == 1 {
		return at(0)
	}
	f := t * float64(len(c.nodes)-1)
	i := min(int(f), len(c.nodes)-2)
	a := at(i)
	return a + (at(i+1)-a)*(f-float64(i))
}

// A chain joins bezier segments whose slopes are given at the nodes.
func (c *curve) chained(x float64, s *scope) float64 {
	n := c.chain
	if x <= n[0].at {
		return orNumber(n[0].left, s, 0)
	}
	if last := n[len(n)-1]; x >= last.at {
		return orNumber(last.right, s, 0)
	}
	i := sort.Search(len(n), func(i int) bool { return n[i].at > x }) - 1
	a, b := n[i], n[i+1]
	width := b.at - a.at
	t := (x - a.at) / width
	p0, p3 := orNumber(a.right, s, 0), orNumber(b.left, s, 0)
	p1, p2 := p0+orNumber(a.rightSlope, s, 0)*width/3, p3-orNumber(b.leftSlope, s, 0)*width/3
	u := 1 - t
	return u*u*u*p0 + 3*u*u*t*p1 + 3*u*t*t*p2 + t*t*t*p3
}

func (t *effectTint) color(s *scope) [4]float64 {
	out := [4]float64{1, 1, 1, 1}
	if len(t.stops) == 0 {
		return out
	}
	x := orNumber(t.input, s, 0)
	hi := sort.Search(len(t.stops), func(i int) bool { return t.stops[i].at >= x })
	a, b := t.stops[max(0, hi-1)], t.stops[min(hi, len(t.stops)-1)]
	for i := range out {
		v := orNumber(a.color[i], s, 1)
		if b.at > a.at && x > a.at {
			v += (orNumber(b.color[i], s, 1) - v) * (x - a.at) / (b.at - a.at)
		}
		out[i] = max(0, min(1, v))
	}
	return out
}
