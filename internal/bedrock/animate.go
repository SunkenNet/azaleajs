package bedrock

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"maps"
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

const (
	loopOnce = iota
	loopRepeat
	loopHold
)

type animation struct {
	id         string
	loop       int
	length     float64
	timeUpdate *molang
	bones      map[string]*boneAnim
	events     []animEvent
	// An animation waits before it starts and before each repeat.
	startDelay, loopDelay *molang
	// weight scales the animation on top of who plays it.
	weight *molang
	// override resets the bones that it moves before it moves them.
	override bool
	order    []string
}

// Timeline scripts, particle effects and sound effects keyed to an
// animation's local time.
type animEvent struct {
	time    float64
	kind    string
	scripts []*molang
	effect  string
	locator string
	bind    bool
}

type boneAnim struct {
	rotation, position, scale *animChannel
	// free turns a bone against the entity instead of its parent.
	free bool
}

type animChannel struct {
	constant [3]*molang
	keys     []keyframe
}

type keyframe struct {
	time      float64
	pre, post [3]*molang
	smooth    bool
	step      bool
}

func parseTriple(raw json.RawMessage) ([3]*molang, error) {
	var out [3]*molang
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		turns := len(list) > 0 && len(list) <= 3 && list[0][0] == '{' && !bytes.Contains(list[0], []byte("expression"))
		if len(list) == 1 && !turns {
			list = []json.RawMessage{list[0], list[0], list[0]}
		}
		if len(list) != 3 && !turns {
			return out, fmt.Errorf("expected three values, got %d", len(list))
		}
		for i, r := range list {
			axis := i
			// Old files turn about one named axis after the other.
			var named map[string]json.RawMessage
			if json.Unmarshal(r, &named) == nil && len(named) == 1 {
				for name, turn := range named {
					if at := strings.Index("xyz", name); at >= 0 && len(name) == 1 {
						axis, r = at, turn
					}
				}
			}
			m, err := compileField(r)
			if err != nil {
				return out, err
			}
			if out[axis] != nil {
				m = mustMolang("(" + out[axis].source + ") + (" + m.source + ")")
			}
			out[axis] = m
		}
		for i := range out {
			if out[i] == nil {
				out[i] = mustMolang("0")
			}
		}
		return out, nil
	}
	m, err := compileField(raw)
	if err != nil {
		return out, err
	}
	return [3]*molang{m, m, m}, nil
}

func parseChannel(raw json.RawMessage) (*animChannel, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil || keys == nil {
		c, err := parseTriple(raw)
		if err != nil {
			return nil, err
		}
		return &animChannel{constant: c}, nil
	}
	ch := &animChannel{}
	for at, value := range keys {
		t, err := parseTime("keyframe", at)
		if err != nil {
			return nil, err
		}
		k := keyframe{time: t}
		var detail struct {
			Pre, Post json.RawMessage
			LerpMode  string `json:"lerp_mode"`
		}
		if json.Unmarshal(value, &detail) == nil && (detail.Pre != nil || detail.Post != nil || detail.LerpMode != "") {
			if detail.Pre == nil {
				detail.Pre = detail.Post
			}
			if detail.Post == nil {
				detail.Post = detail.Pre
			}
			if k.pre, err = parseTriple(detail.Pre); err != nil {
				return nil, err
			}
			if k.post, err = parseTriple(detail.Post); err != nil {
				return nil, err
			}
			k.smooth = detail.LerpMode == "catmullrom"
			k.step = detail.LerpMode == "step"
		} else {
			if k.pre, err = parseTriple(value); err != nil {
				return nil, err
			}
			k.post = k.pre
		}
		ch.keys = append(ch.keys, k)
	}
	sort.Slice(ch.keys, func(i, j int) bool { return ch.keys[i].time < ch.keys[j].time })
	return ch, nil
}

func (a *assets) parseAnimations(data []byte) error {
	var file struct {
		Animations map[string]struct {
			Loop            json.RawMessage
			AnimationLength float64         `json:"animation_length"`
			AnimTimeUpdate  json.RawMessage `json:"anim_time_update"`
			StartDelay      json.RawMessage `json:"start_delay"`
			LoopDelay       json.RawMessage `json:"loop_delay"`
			BlendWeight     json.RawMessage `json:"blend_weight"`
			Override        bool            `json:"override_previous_animation"`
			Bones           map[string]struct {
				Rotation, Position, Scale json.RawMessage
				RelativeTo                struct{ Rotation string } `json:"relative_to"`
			}
			Timeline        map[string]json.RawMessage
			ParticleEffects map[string]json.RawMessage `json:"particle_effects"`
			SoundEffects    map[string]json.RawMessage `json:"sound_effects"`
		}
	}
	if err := decodeJSON(data, &file); err != nil {
		return err
	}
	for id, def := range file.Animations {
		an := &animation{id: id, length: def.AnimationLength, bones: map[string]*boneAnim{}, override: def.Override}
		switch strings.Trim(string(def.Loop), `"`) {
		case "true":
			an.loop = loopRepeat
		case "hold_on_last_frame":
			an.loop = loopHold
		}
		var err error
		if an.timeUpdate, err = compileField(def.AnimTimeUpdate); err != nil {
			return fmt.Errorf("%s anim_time_update: %w", id, err)
		}
		for name, f := range map[string]struct {
			raw json.RawMessage
			to  **molang
		}{"start_delay": {def.StartDelay, &an.startDelay}, "loop_delay": {def.LoopDelay, &an.loopDelay}, "blend_weight": {def.BlendWeight, &an.weight}} {
			if *f.to, err = compileField(f.raw); err != nil {
				return fmt.Errorf("%s %s: %w", id, name, err)
			}
		}
		longest := 0.0
		for name, b := range def.Bones {
			ba := &boneAnim{free: b.RelativeTo.Rotation == "entity"}
			for target, raw := range map[**animChannel]json.RawMessage{&ba.rotation: b.Rotation, &ba.position: b.Position, &ba.scale: b.Scale} {
				ch, err := parseChannel(raw)
				if err != nil {
					return fmt.Errorf("%s bone %s: %w", id, name, err)
				}
				*target = ch
				if ch != nil && len(ch.keys) > 0 {
					longest = max(longest, ch.keys[len(ch.keys)-1].time)
				}
			}
			an.bones[strings.ToLower(name)] = ba
		}
		if an.events, err = parseEvents(def.Timeline, def.ParticleEffects, def.SoundEffects); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		for _, e := range an.events {
			longest = max(longest, e.time)
		}
		if an.length <= 0 {
			an.length = longest
		}
		a.animations[id] = an
	}
	return nil
}

func parseTime(kind, at string) (float64, error) {
	t, err := strconv.ParseFloat(at, 64)
	if err != nil || t < 0 || t > 3600 {
		return 0, fmt.Errorf("bad %s time %q", kind, at)
	}
	return t, nil
}

// A value that is either one item or a list of them.
func oneOrMany(raw json.RawMessage) []json.RawMessage {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	return []json.RawMessage{raw}
}

func parseEvents(timeline, particles, sounds map[string]json.RawMessage) ([]animEvent, error) {
	var events []animEvent
	for at, raw := range timeline {
		t, err := parseTime("event", at)
		if err != nil {
			return nil, err
		}
		scripts, err := compileList(oneOrMany(raw))
		if err != nil {
			return nil, fmt.Errorf("timeline %s: %w", at, err)
		}
		events = append(events, animEvent{time: t, kind: "timeline", scripts: scripts})
	}
	for kind, table := range map[string]map[string]json.RawMessage{"particle": particles, "sound": sounds} {
		for at, raw := range table {
			t, err := parseTime("event", at)
			if err != nil {
				return nil, err
			}
			for _, item := range oneOrMany(raw) {
				var def struct {
					Effect          string
					Locator         string
					PreEffectScript string `json:"pre_effect_script"`
					BindToActor     *bool  `json:"bind_to_actor"`
				}
				if err := json.Unmarshal(item, &def); err != nil || def.Effect == "" {
					return nil, fmt.Errorf("%s_effects %s: expected an effect", kind, at)
				}
				e := animEvent{time: t, kind: kind, effect: strings.ToLower(def.Effect), locator: strings.ToLower(def.Locator),
					bind: def.BindToActor == nil || *def.BindToActor}
				if def.PreEffectScript != "" {
					m, err := parseMolang(def.PreEffectScript)
					if err != nil {
						return nil, fmt.Errorf("%s_effects %s: %w", kind, at, err)
					}
					e.scripts = []*molang{m}
				}
				events = append(events, e)
			}
		}
	}
	// Ties keep a fixed order: timeline scripts, then particles, then sounds.
	rank := map[string]int{"timeline": 0, "particle": 1, "sound": 2}
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].time != events[j].time {
			return events[i].time < events[j].time
		}
		if rank[events[i].kind] != rank[events[j].kind] {
			return rank[events[i].kind] < rank[events[j].kind]
		}
		return events[i].effect < events[j].effect
	})
	return events, nil
}

// blend_transition is a duration for a linear cross-fade, or keyframes of
// the outgoing state's weight over time for an eased one.
func parseBlend(raw json.RawMessage) (float64, [][2]float64, error) {
	if len(raw) == 0 {
		return 0, nil, nil
	}
	var seconds float64
	if json.Unmarshal(raw, &seconds) == nil {
		return max(0, seconds), nil, nil
	}
	var keys map[string]float64
	if err := json.Unmarshal(raw, &keys); err != nil {
		return 0, nil, fmt.Errorf("expected seconds or keyframes")
	}
	var curve [][2]float64
	for at, weight := range keys {
		t, err := parseTime("event", at)
		if err != nil {
			return 0, nil, err
		}
		curve = append(curve, [2]float64{t, math.Max(0, math.Min(1, weight))})
	}
	sort.Slice(curve, func(i, j int) bool { return curve[i][0] < curve[j][0] })
	if len(curve) == 0 {
		return 0, nil, nil
	}
	return curve[len(curve)-1][0], curve, nil
}

func interpolate(curve [][2]float64, t float64) float64 {
	if t <= curve[0][0] {
		return curve[0][1]
	}
	for i := 1; i < len(curve); i++ {
		if t <= curve[i][0] {
			a, b := curve[i-1], curve[i]
			return a[1] + (b[1]-a[1])*(t-a[0])/(b[0]-a[0])
		}
	}
	return curve[len(curve)-1][1]
}

type animController struct {
	id      string
	initial string
	states  map[string]*controllerState
}

type controllerState struct {
	name        string
	animations  []weighted
	transitions []weighted
	onEntry     []*molang
	onExit      []*molang
	blend       float64
	blendCurve  [][2]float64
}

func (a *assets) parseControllers(data []byte) error {
	var file struct {
		Controllers map[string]struct {
			InitialState string `json:"initial_state"`
			States       map[string]struct {
				Animations      []json.RawMessage
				Transitions     []json.RawMessage
				OnEntry         []json.RawMessage `json:"on_entry"`
				OnExit          []json.RawMessage `json:"on_exit"`
				BlendTransition json.RawMessage   `json:"blend_transition"`
			}
		} `json:"animation_controllers"`
	}
	if err := decodeJSON(data, &file); err != nil {
		return err
	}
	for id, def := range file.Controllers {
		c := &animController{id: id, initial: def.InitialState, states: map[string]*controllerState{}}
		if c.initial == "" {
			c.initial = "default"
		}
		for name, s := range def.States {
			st := &controllerState{name: name}
			var err error
			if st.blend, st.blendCurve, err = parseBlend(s.BlendTransition); err != nil {
				return fmt.Errorf("%s.%s blend_transition: %w", id, name, err)
			}
			if st.animations, err = parseWeighted(s.Animations); err != nil {
				return fmt.Errorf("%s.%s animations: %w", id, name, err)
			}
			if st.transitions, err = parseWeighted(s.Transitions); err != nil {
				return fmt.Errorf("%s.%s transitions: %w", id, name, err)
			}
			if st.onEntry, err = compileList(s.OnEntry); err != nil {
				return fmt.Errorf("%s.%s on_entry: %w", id, name, err)
			}
			if st.onExit, err = compileList(s.OnExit); err != nil {
				return fmt.Errorf("%s.%s on_exit: %w", id, name, err)
			}
			c.states[name] = st
		}
		for _, st := range c.states {
			for _, t := range st.transitions {
				if c.states[t.name] == nil {
					return fmt.Errorf("%s.%s: transition to unknown state %s", id, st.name, t.name)
				}
			}
		}
		if c.states[c.initial] == nil {
			return fmt.Errorf("%s: missing initial state %s", id, c.initial)
		}
		a.controllers[id] = c
	}
	return nil
}

func (an *animation) sample(ch *animChannel, t float64, s *scope, now mgl64.Vec3) mgl64.Vec3 {
	eval := func(m [3]*molang) mgl64.Vec3 {
		var out mgl64.Vec3
		for i := range out {
			s.this = now[i]
			out[i] = finite(m[i].number(s))
		}
		return out
	}
	if len(ch.keys) == 0 {
		return eval(ch.constant)
	}
	keys := ch.keys
	if t <= keys[0].time {
		return eval(keys[0].pre)
	}
	last := keys[len(keys)-1]
	if t >= last.time {
		return eval(last.post)
	}
	i := sort.Search(len(keys), func(i int) bool { return keys[i].time > t }) - 1
	a, b := keys[i], keys[i+1]
	alpha := (t - a.time) / (b.time - a.time)
	if a.step {
		return eval(a.post)
	}
	p1, p2 := eval(a.post), eval(b.pre)
	if !a.smooth && !b.smooth {
		return p1.Add(p2.Sub(p1).Mul(alpha))
	}
	p0, p3 := p1, p2
	if i > 0 {
		p0 = eval(keys[i-1].post)
	}
	if i+2 < len(keys) {
		p3 = eval(keys[i+2].pre)
	}
	var out mgl64.Vec3
	for k := range 3 {
		out[k] = catmullRom(p0[k], p1[k], p2[k], p3[k], alpha)
	}
	return out
}

func catmullRom(p0, p1, p2, p3, t float64) float64 {
	return .5 * (2*p1 + (-p0+p2)*t + (2*p0-5*p1+4*p2-p3)*t*t + (-p0+3*p1-3*p2+p3)*t*t*t)
}

// The animation-local time after looping, and whether a non-looping
// animation still contributes.
func (an *animation) localTime(elapsed float64) (float64, bool) { return an.timeOf(elapsed, 0) }

// timeOf is localTime with a pause before each repeat, in which the last frame
// stays.
func (an *animation) timeOf(elapsed, pause float64) (float64, bool) {
	if elapsed < 0 {
		return 0, false
	}
	if an.length <= 0 {
		return elapsed, true
	}
	switch an.loop {
	case loopRepeat:
		return min(an.length, math.Mod(elapsed, an.length+pause)), true
	case loopHold:
		return min(elapsed, an.length), true
	}
	return elapsed, elapsed <= an.length+1e-9
}

// Per-actor client state. Everything advances in whole ticks so live frames
// and replays of the same inputs are identical.
type animator struct {
	entity      *clientEntity
	assets      *assets
	vars        map[string]value
	rng         *rand.Rand
	initialized bool
	life        float64
	loose       map[string]*playing
	controllers map[string]*controllerRun
	pose        []renderedModel
	problems    map[string]bool
	distance    float64
	speed       float64
	last        vec
	hasLast     bool
	emits       []pendingEmit
	fired       []firedEvent
	view        *actorView
	// play starts a sound for this actor and reports whether it is audible.
	play func(name string, f soundFile, def *soundDefinition) bool
	// context is what an attachable knows of the slot it is in, and item what
	// it stands for.
	context map[string]value
	item    itemStack
	// played are the animations that the server started on top.
	played []*playedRun
	moved  vec
	rise   float64
	// burning and useTime count the seconds of fire and of using an item.
	burning, useTime float64
}

// playedRun is an animation or a controller that AnimateEntity started.
type playedRun struct {
	name       string
	an         *animation
	clock      *playing
	run        *controllerRun
	stop       *molang
	next       string
	controller string
	blendOut   float64
	// ending counts the seconds since it began to fade out.
	ending float64
	fading bool
}

const maxPlayed = 32

const firedLog = 16

type pendingEmit struct {
	effect  string
	locator string
	vars    map[string]value
	bind    bool
}

type firedEvent struct {
	Kind      string  `json:"kind"`
	Name      string  `json:"name"`
	Animation string  `json:"animation"`
	Time      float64 `json:"time"`
	// For a sound defined by a pack: the file chosen by weight, and whether
	// a pack ships it. Vanilla sounds leave these empty.
	File    string `json:"file,omitempty"`
	Present bool   `json:"present,omitempty"`
	Played  bool   `json:"played,omitempty"`
}

type playing struct {
	elapsed float64
	weight  float64
	fired   float64
	begun   bool
	// wait is what is left of a start delay, and pause the one between repeats.
	wait, pause float64
	// nested is the run of a controller that a state plays as an animation.
	nested *controllerRun
}

type controllerRun struct {
	depth    int
	def      *animController
	state    string
	time     float64
	times    map[string]*playing
	previous *blendOut
	weight   float64
	entered  int
}

type blendOut struct {
	state    string
	times    map[string]*playing
	elapsed  float64
	duration float64
	curve    [][2]float64
}

func (b *blendOut) incoming() float64 {
	if len(b.curve) == 0 {
		return b.elapsed / b.duration
	}
	return 1 - interpolate(b.curve, b.elapsed)
}

type renderedModel struct {
	renderer  string
	geometry  *geometry
	texture   string
	pose      []boneTransform
	materials []material
	scale     mgl64.Vec3
	tint      tint
	uvAnim    uvAnim
	// layers are more textures over the first, for blended materials.
	layers []string
	lit    bool
	// dyed tells that the colour of the item belongs on the texture.
	dyed bool
}

// uv_anim moves and scales texture coordinates in units of the whole texture.
type uvAnim struct {
	offset, scale [2]float64
	set           bool
}

// Render controller colour multiplies the texture; each overlay (overlay,
// on-fire, then hurt colour) mixes toward its colour by its alpha.
type tint struct {
	color    [4]float64
	overlays [][4]float64
	set      bool
}

// The red flash a hurt actor shows unless its render controller sets
// is_hurt_color to {}.
var defaultHurtColor = [4]float64{1, 0, 0, .5}

const hurtTicks = 10

func (t tint) apply(im *image.NRGBA) *image.NRGBA {
	if !t.set {
		return im
	}
	out := image.NewNRGBA(im.Rect)
	copy(out.Pix, im.Pix)
	for o := 0; o < len(out.Pix); o += 4 {
		for j := range 3 {
			c := float64(out.Pix[o+j]) / 255
			c *= 1 + (t.color[j]-1)*t.color[3]
			for _, o := range t.overlays {
				c += (o[j] - c) * o[3]
			}
			out.Pix[o+j] = uint8(math.Round(255 * math.Max(0, math.Min(1, c))))
		}
	}
	return out
}

func newAnimator(e *clientEntity, a *assets, seed uint64) *animator {
	return &animator{entity: e, assets: a, vars: map[string]value{}, rng: rand.New(rand.NewPCG(seed, 0x6d6f6c616e67)),
		loose: map[string]*playing{}, controllers: map[string]*controllerRun{}, problems: map[string]bool{}}
}

func (m *animator) problem(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if len(m.problems) < 32 {
		m.problems[msg] = true
	}
}

// The actor-side values that queries read.
type actorView struct {
	actor                      *actor
	s                          *session
	variant, markVariant, skin int32
	properties                 map[string]value
	health, maxHealth          float64
	yaw                        float32
	onGround                   bool
	position                   vec
	scale                      float64
	time                       float64
	day                        float64
	hurt                       int
	onFire                     bool
	id                         uint64
	kind                       string
	world                      *actorWorld
}

// The modelled actors of one tick, for queries that reach other actors.
type actorWorld struct {
	views     map[uint64]*actorView
	animators map[uint64]*animator
	order     []uint64
}

type entityRef struct{ id uint64 }

const maxNearbyRadius = 64

func (h *actorHost) entity(ref any) (molangHost, map[string]value, bool) {
	r, ok := ref.(entityRef)
	if !ok || h.a.world == nil {
		return nil, nil, false
	}
	view, m := h.a.world.views[r.id], h.a.world.animators[r.id]
	if view == nil || m == nil {
		return nil, nil, false
	}
	return &actorHost{m: m, a: view}, m.vars, true
}

// Nearby modelled actors, nearest first, optionally of one type.
func (h *actorHost) nearby(args []value, exceptSelf bool) value {
	w := h.a.world
	if w == nil || len(args) == 0 {
		return value{}
	}
	radius := math.Min(maxNearbyRadius, args[0].n)
	kind := ""
	if len(args) > 1 {
		kind = args[1].s
	}
	type hit struct {
		id   uint64
		dist float64
	}
	var hits []hit
	for _, id := range w.order {
		v := w.views[id]
		if exceptSelf && id == h.a.id || kind != "" && v.kind != kind {
			continue
		}
		if d := float64(v.position.Sub(h.a.position).Len()); d <= radius {
			hits = append(hits, hit{id, d})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].dist < hits[j].dist })
	out := value{list: []value{}}
	for _, x := range hits {
		out.list = append(out.list, value{ref: entityRef{x.id}})
	}
	return out
}

type actorHost struct {
	m         *animator
	a         *actorView
	geometry  *geometry
	animTime  float64
	stateTime float64
	finishAll bool
	finishAny bool
	renderer  *renderController
}

func (h *actorHost) query(name string, args []value) value {
	a := h.a
	switch name {
	case "anim_time":
		return num(h.animTime)
	case "life_time":
		return num(h.m.life)
	case "delta_time":
		return num(.05)
	case "time_stamp":
		if a.s == nil || !a.s.sky.known {
			return num(math.Floor(a.time * 20))
		}
	case "frame_alpha":
		return num(0)
	case "variant":
		return num(float64(a.variant))
	case "mark_variant":
		return num(float64(a.markVariant))
	case "skin_id":
		return num(float64(a.skin))
	case "property", "has_property":
		v, ok := a.properties[strings.ToLower(args[0].s)]
		if name == "has_property" {
			return boolean(ok)
		}
		if !ok {
			h.m.problem("query.property: %s is not synced for %s", args[0].s, h.m.entity.id)
		}
		return v
	case "health":
		return num(a.health)
	case "max_health":
		return num(a.maxHealth)
	case "is_alive":
		return boolean(a.health > 0 || a.maxHealth == 0)
	case "is_on_ground":
		return boolean(a.onGround)
	case "is_moving":
		return boolean(h.m.speed > .01)
	case "ground_speed":
		return num(h.m.speed)
	case "modified_distance_moved":
		return num(h.m.distance)
	case "body_y_rotation":
		return num(float64(a.yaw))
	case "head_y_rotation":
		if a.actor != nil {
			return num(float64(a.actor.HeadYaw))
		}
		return num(float64(a.yaw))
	case "target_y_rotation":
		// What the head turns against the body.
		if a.actor != nil {
			return num(wrapDegrees(float64(a.actor.HeadYaw) - float64(a.yaw)))
		}
	case "all_animations_finished":
		return boolean(h.finishAll)
	case "any_animation_finished":
		return boolean(h.finishAny)
	case "position":
		axis := int(args[0].n)
		if axis >= 0 && axis < 3 {
			return num(float64(a.position[axis]))
		}
	case "scale":
		return num(a.scale)
	case "is_on_fire":
		return boolean(a.onFire)
	case "get_nearby_entities", "get_nearby_entities_except_self":
		return h.nearby(args, name == "get_nearby_entities_except_self")
	case "hurt_time":
		return num(float64(a.hurt))
	case "state_time":
		return num(h.stateTime)
	case "actor_count":
		if a.world != nil {
			return num(float64(len(a.world.order)))
		}
	}
	return h.more(name, args)
}

// skinResource stands for what a player brings of its own, in place of the
// texture and the geometry that a pack names for all players.
const skinResource = "\x00skin"

func (m *animator) looks() *playerLook {
	if m.view == nil || m.view.s == nil || m.view.actor == nil {
		return &playerLook{}
	}
	return m.view.s.looks(m.view.actor)
}

func (m *animator) geometryOf(id string) *geometry {
	if id == skinResource {
		return m.looks().model()
	}
	return m.assets.geometries[id]
}

func (m *animator) textureOf(name string) (*image.NRGBA, error) {
	if name == skinResource {
		return m.looks().texture(), nil
	}
	return m.assets.texture(name)
}

func (h *actorHost) resource(kind, name string) value {
	e := h.m.entity
	var table map[string]string
	switch kind {
	case "geometry":
		table = e.geometry
	case "texture":
		table = e.textures
	case "material":
		table = e.materials
	}
	if name == "default" && kind != "material" && h.a.kind == "minecraft:player" && !h.attached() {
		return text(skinResource)
	}
	if v, ok := table[name]; ok {
		return text(v)
	}
	h.m.problem("%s.%s is not defined by %s", kind, name, e.id)
	return value{}
}

func (h *actorHost) array(name string, index value) value {
	if h.renderer == nil {
		return value{}
	}
	items, ok := h.renderer.arrays[name]
	if !ok || len(items) == 0 {
		h.m.problem("array.%s is not defined by %s", name, h.renderer.id)
		return value{}
	}
	i := min(len(items)-1, max(0, int(math.Floor(index.n))))
	return items[i].eval(h.scope())
}

// attached tells the animator of an item from that of an entity.
func (h *actorHost) attached() bool {
	_, ok := h.m.context["item_slot"]
	return ok
}

func (h *actorHost) scope() *scope {
	return &scope{host: h, variables: h.m.vars, rng: h.m.rng, context: h.m.context}
}

func (m *animator) resolveAnimation(alias string) (*animation, *animController) {
	id, ok := m.entity.animations[strings.ToLower(alias)]
	if !ok {
		id = alias
	}
	if an := m.assets.animations[id]; an != nil {
		return an, nil
	}
	if c := m.assets.controllers[id]; c != nil {
		return nil, c
	}
	m.problem("animation %s does not resolve", alias)
	return nil, nil
}

func weightOf(w weighted, h *actorHost) float64 {
	if w.weight == nil {
		return 1
	}
	return w.weight.number(h.scope())
}

// clock starts an animation's clock on its first tick and advances it on later ones.
func clock(times map[string]*playing, name string, an *animation, h *actorHost) *playing {
	p := times[name]
	if p == nil {
		p = &playing{}
		if an.startDelay != nil {
			p.wait = max(0, finite(an.startDelay.number(h.scope())))
		}
		if an.loopDelay != nil {
			p.pause = max(0, finite(an.loopDelay.number(h.scope())))
		}
		times[name] = p
	} else {
		advance(p, an, h)
	}
	return p
}

func advance(p *playing, an *animation, h *actorHost) {
	if p.wait > 0 {
		p.wait = max(0, p.wait-.05)
		return
	}
	if an.timeUpdate != nil {
		h.animTime = p.elapsed
		p.elapsed = finite(an.timeUpdate.number(h.scope()))
		return
	}
	p.elapsed += .05
}

// Fire every event whose time the animation passed since the last tick,
// including events at time zero when it starts and once per loop.
func (m *animator) fire(an *animation, p *playing, h *actorHost) {
	if len(an.events) == 0 || p.wait > 0 {
		return
	}
	from, to, first := p.fired, p.elapsed, !p.begun
	p.fired, p.begun = to, true
	if !first && to <= from {
		return
	}
	type due struct {
		at float64
		e  *animEvent
	}
	var list []due
	for i := range an.events {
		e := &an.events[i]
		for k := 0; k < 64; k++ {
			at := e.time
			if k > 0 {
				if an.loop != loopRepeat || an.length <= 0 {
					break
				}
				at += float64(k) * (an.length + p.pause)
			}
			if at > to+1e-9 {
				break
			}
			if first && k == 0 || at > from+1e-9 {
				list = append(list, due{at, e})
			}
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].at < list[j].at })
	for _, d := range list {
		m.trigger(an, d.e, d.at, h)
	}
}

func (m *animator) trigger(an *animation, e *animEvent, at float64, h *actorHost) {
	local, _ := an.localTime(at)
	h.animTime = local
	name := e.effect
	switch e.kind {
	case "timeline":
		evalList(e.scripts, h.scope())
	case "particle":
		id, ok := m.entity.particles[e.effect]
		if !ok {
			m.problem("particle effect %s is not defined by %s", e.effect, m.entity.id)
			return
		}
		// pre_effect_script sets the emitter's own variables; queries still
		// read the actor that fired it.
		vars := map[string]value{}
		evalList(e.scripts, &scope{host: h, variables: vars, rng: m.rng})
		m.emits = append(m.emits, pendingEmit{id, e.locator, vars, e.bind})
		name = id
	case "sound":
		id, ok := m.entity.sounds[e.effect]
		if !ok {
			m.problem("sound effect %s is not defined by %s", e.effect, m.entity.id)
			return
		}
		name = id
	}
	fired := firedEvent{Kind: e.kind, Name: name, Animation: an.id, Time: round3(m.life)}
	if def := m.assets.sounds[strings.ToLower(name)]; e.kind == "sound" && def != nil {
		if f, ok := def.pick(m.rng); ok {
			fired.File, fired.Present = f.name, f.present
			if !f.present {
				m.problem("sound %s plays %s, which no pack provides", name, f.name)
			} else if m.play != nil {
				fired.Played = m.play(name, f, def)
			}
		}
	}
	if len(m.fired) == firedLog {
		m.fired = m.fired[1:]
	}
	m.fired = append(m.fired, fired)
}

// Weighted choice, as the game picks among a definition's files.
func (d *soundDefinition) pick(rng *rand.Rand) (soundFile, bool) {
	total := 0
	for _, f := range d.files {
		total += f.weight
	}
	if total == 0 {
		return soundFile{}, false
	}
	n := rng.IntN(total)
	for _, f := range d.files {
		if n < f.weight {
			return f, true
		}
		n -= f.weight
	}
	return soundFile{}, false
}

func (m *animator) finished(state *controllerState, times map[string]*playing) (all, any bool) {
	all = true
	for _, w := range state.animations {
		an, _ := m.resolveAnimation(w.name)
		p := times[w.name]
		done := an == nil || p != nil && p.wait <= 0 && p.elapsed >= an.length-1e-9
		all = all && done
		any = any || done
	}
	return all, any && len(state.animations) > 0
}

func (m *animator) runController(run *controllerRun, h *actorHost) {
	state := run.def.states[run.state]
	h.stateTime = run.time
	h.finishAll, h.finishAny = m.finished(state, run.times)
	for _, t := range state.transitions {
		h.animTime = run.time
		if t.weight == nil || !t.weight.eval(h.scope()).truth() {
			continue
		}
		evalList(state.onExit, h.scope())
		if state.blend > 0 {
			run.previous = &blendOut{state: run.state, times: run.times, duration: state.blend, curve: state.blendCurve}
		} else {
			run.previous = nil
		}
		run.state, run.time, run.times = t.name, 0, map[string]*playing{}
		run.entered++
		state = run.def.states[t.name]
		evalList(state.onEntry, h.scope())
		break
	}
	for _, w := range state.animations {
		an, c := m.resolveAnimation(w.name)
		if c != nil {
			m.runNested(run, w, c, h)
			continue
		}
		if an == nil {
			continue
		}
		p := clock(run.times, w.name, an, h)
		if run.weight > 0 {
			m.fire(an, p, h)
		}
		h.animTime = p.elapsed
		p.weight = weightOf(w, h)
	}
	run.time += .05
	if b := run.previous; b != nil {
		b.elapsed += .05
		if b.elapsed >= b.duration {
			run.previous = nil
		} else {
			prev := run.def.states[b.state]
			for _, w := range prev.animations {
				an, _ := m.resolveAnimation(w.name)
				if p := b.times[w.name]; an != nil && p != nil {
					advance(p, an, h)
				}
			}
		}
	}
}

const maxNesting = 8

// runNested runs a controller that a state lists among its animations.
func (m *animator) runNested(run *controllerRun, w weighted, c *animController, h *actorHost) {
	p := run.times[w.name]
	if p == nil {
		if run.depth >= maxNesting {
			m.problem("animation controllers nest more than %d deep", maxNesting)
			return
		}
		p = &playing{nested: m.startController(c, h)}
		p.nested.depth = run.depth + 1
		run.times[w.name] = p
	}
	p.weight = weightOf(w, h)
	p.nested.weight = p.weight
	stateTime, all, any := h.stateTime, h.finishAll, h.finishAny
	m.runController(p.nested, h)
	h.stateTime, h.finishAll, h.finishAny = stateTime, all, any
}

func (m *animator) startController(c *animController, h *actorHost) *controllerRun {
	run := &controllerRun{def: c, state: c.initial, times: map[string]*playing{}}
	evalList(c.states[c.initial].onEntry, h.scope())
	return run
}

// playOn starts an animation that the server asks for, in place of one that
// runs under the same controller name.
func (m *animator) playOn(p *playedAnimation) {
	r := &playedRun{name: p.Animation, next: p.Next, controller: p.Controller, blendOut: max(0, min(60, finite(float64(p.BlendOut))))}
	if p.Stop != "" {
		stop, err := parseMolang(p.Stop)
		if err != nil {
			m.problem("the stop expression of %s: %v", p.Animation, err)
		}
		r.stop = stop
	}
	h := &actorHost{m: m, a: m.view}
	an, c := m.resolveAnimation(p.Animation)
	switch {
	case c != nil:
		r.run = m.startController(c, h)
		r.run.weight = 1
		if p.Next != "" && c.states[p.Next] != nil {
			r.run.state = p.Next
		}
	case an != nil:
		r.an, r.clock = an, nil
	default:
		p.State = "unknown animation"
		return
	}
	for _, old := range m.played {
		if old.controller == r.controller {
			old.fading = true
		}
	}
	if len(m.played) == maxPlayed {
		m.played = m.played[1:]
	}
	m.played = append(m.played, r)
}

// stepPlayed moves the server's animations on, and ends them when their stop
// expression holds or when one that does not repeat is over.
func (m *animator) stepPlayed(h *actorHost) {
	kept := m.played[:0]
	var ended []*playedRun
	for _, r := range m.played {
		over := false
		if r.run != nil {
			m.runController(r.run, h)
		} else {
			times := map[string]*playing{}
			if r.clock != nil {
				times[r.name] = r.clock
			}
			r.clock = clock(times, r.name, r.an, h)
			r.clock.weight = 1
			m.fire(r.an, r.clock, h)
			h.animTime, _ = r.an.timeOf(r.clock.elapsed, r.clock.pause)
			over = r.an.loop == loopOnce && r.an.length > 0 && r.clock.wait <= 0 && r.clock.elapsed >= r.an.length
			// Expressions ask for the animation as if it were a state.
			h.finishAll = r.an.length > 0 && r.clock.elapsed >= r.an.length-1e-9
			h.finishAny = h.finishAll
		}
		if r.stop != nil && r.stop.eval(h.scope()).truth() || over {
			r.fading = true
		}
		h.finishAll, h.finishAny = false, false
		if r.fading {
			if r.ending += .05; r.blendOut <= 0 || r.ending >= r.blendOut+1e-9 {
				ended = append(ended, r)
				continue
			}
		}
		kept = append(kept, r)
	}
	clear(m.played[len(kept):])
	m.played = kept
	for _, r := range ended {
		m.playNext(r, h)
	}
}

// playNext follows an animation that ended: with the next state of the entity's
// own controller that it ran under, or with another animation of the entity.
func (m *animator) playNext(r *playedRun, h *actorHost) {
	if r.next == "" || r.next == "default" || r.run != nil {
		return
	}
	for alias, run := range m.controllers {
		if state := run.def.states[r.next]; state != nil && (alias == r.controller || run.def.id == r.controller) {
			evalList(run.def.states[run.state].onExit, h.scope())
			run.state, run.time, run.times, run.previous = r.next, 0, map[string]*playing{}, nil
			run.entered++
			evalList(state.onEntry, h.scope())
			return
		}
	}
	if _, known := m.entity.animations[strings.ToLower(r.next)]; known {
		m.playOn(&playedAnimation{Animation: r.next, Controller: r.controller, BlendOut: float32(r.blendOut)})
	}
}

func (r *playedRun) weight() float64 {
	if !r.fading || r.blendOut <= 0 {
		return 1
	}
	return max(0, 1-r.ending/r.blendOut)
}

// One client tick: scripts, controller transitions and animation clocks.
func (m *animator) tick(a *actorView) {
	m.view = a
	h := &actorHost{m: m, a: a}
	if m.hasLast {
		d := a.position.Sub(m.last)
		step := math.Hypot(float64(d[0]), float64(d[2]))
		m.speed = step * 20
		m.distance += step
		m.moved, m.rise = d, float64(d[1])*20
	}
	m.burning = boolFloat(a.onFire) * (m.burning + .05)
	if a.actor != nil {
		m.useTime = boolFloat(a.actor.flag(protocol.EntityDataFlagUsingItem)) * (m.useTime + .05)
	}
	m.last, m.hasLast = a.position, true
	if !m.initialized {
		m.initialized = true
		evalList(m.entity.initialize, h.scope())
	}
	evalList(m.entity.preAnimate, h.scope())
	if a.actor != nil && !h.attached() {
		for _, w := range a.actor.items {
			if w != nil && w.animator != nil {
				w.animator.entity.parentSetup.eval(h.scope())
			}
		}
	}
	for _, w := range m.entity.animate {
		an, c := m.resolveAnimation(w.name)
		switch {
		case c != nil:
			run := m.controllers[w.name]
			if run == nil {
				run = m.startController(c, h)
				m.controllers[w.name] = run
			}
			run.weight = weightOf(w, h)
			m.runController(run, h)
		case an != nil:
			p := clock(m.loose, w.name, an, h)
			h.animTime = p.elapsed
			p.weight = weightOf(w, h)
			if p.weight > 0 {
				m.fire(an, p, h)
			}
		}
	}
	m.stepPlayed(h)
	m.life += .05
	m.pose = m.render(h)
}

type contribution struct {
	an      *animation
	elapsed float64
	weight  float64
	pause   float64
}

func (p *playing) adds(an *animation, weight float64) contribution {
	elapsed := p.elapsed
	if p.wait > 0 {
		elapsed = -1
	}
	return contribution{an, elapsed, p.weight * weight, p.pause}
}

func (m *animator) contributions() []contribution {
	var list []contribution
	for _, w := range m.entity.animate {
		if p := m.loose[w.name]; p != nil {
			if an, _ := m.resolveAnimation(w.name); an != nil {
				list = append(list, p.adds(an, 1))
			}
		}
		if run := m.controllers[w.name]; run != nil {
			list = m.runContributions(list, run, run.weight)
		}
	}
	for _, r := range m.played {
		if r.run != nil {
			list = m.runContributions(list, r.run, r.weight())
		} else if r.clock != nil {
			c := r.clock.adds(r.an, r.weight())
			if r.fading && r.an.loop == loopOnce {
				// What is over fades from its last frame.
				c.elapsed = min(c.elapsed, r.an.length)
			}
			list = append(list, c)
		}
	}
	return list
}

func (m *animator) runContributions(list []contribution, run *controllerRun, scale float64) []contribution {
	add := func(state string, times map[string]*playing, weight float64) {
		for _, aw := range run.def.states[state].animations {
			p := times[aw.name]
			if p == nil {
				continue
			}
			if p.nested != nil {
				list = m.runContributions(list, p.nested, p.weight*weight*scale)
			} else if an, _ := m.resolveAnimation(aw.name); an != nil {
				list = append(list, p.adds(an, weight*scale))
			}
		}
	}
	in := 1.0
	if b := run.previous; b != nil {
		in = b.incoming()
		add(b.state, b.times, 1-in)
	}
	add(run.state, run.times, in)
	return list
}

func (an *animation) boneNames() []string {
	if an.order == nil {
		an.order = sortedKeys(an.bones)
	}
	return an.order
}

func (m *animator) posed(g *geometry, h *actorHost) []boneTransform {
	pose := identityPose(g)
	m.move(pose, g, h)
	return pose
}

// move adds the animations that play to a pose.
func (m *animator) move(pose []boneTransform, g *geometry, h *actorHost) {
	h.geometry = g
	for _, c := range m.contributions() {
		t, active := c.an.timeOf(c.elapsed, c.pause)
		if !active || c.weight == 0 {
			continue
		}
		h.animTime = t
		s := h.scope()
		if c.an.weight != nil {
			if c.weight *= finite(c.an.weight.number(s)); c.weight == 0 {
				continue
			}
		}
		// Bones in a fixed order, as expressions may draw random numbers.
		for _, name := range c.an.boneNames() {
			ba := c.an.bones[name]
			i, ok := g.index[name]
			if !ok {
				continue
			}
			p := &pose[i]
			if c.an.override {
				*p = boneTransform{scale: mgl64.Vec3{1, 1, 1}}
			}
			p.free = p.free || ba.free
			if ba.rotation != nil {
				r := c.an.sample(ba.rotation, t, s, mgl64.Vec3{-p.rotation[0], -p.rotation[1], p.rotation[2]})
				p.rotation = p.rotation.Add(mgl64.Vec3{-r[0], -r[1], r[2]}.Mul(c.weight))
			}
			if ba.position != nil {
				v := c.an.sample(ba.position, t, s, mgl64.Vec3{-p.position[0], p.position[1], p.position[2]})
				p.position = p.position.Add(mgl64.Vec3{-v[0], v[1], v[2]}.Mul(c.weight))
			}
			if ba.scale != nil {
				v := c.an.sample(ba.scale, t, s, p.scale)
				for k := range 3 {
					p.scale[k] *= 1 + (v[k]-1)*c.weight
				}
			}
		}
	}
}

// plainRenderer draws an entity whose render controller is missing, as the
// game's own iron golem's is.
var plainRenderer = &renderController{id: "plain", geometry: mustMolang("geometry.default"), textures: []*molang{mustMolang("texture.default")}}

func (m *animator) render(h *actorHost) []renderedModel {
	var out []renderedModel
	scale := mgl64.Vec3{1, 1, 1}
	if m.entity.scale != nil {
		scale = scale.Mul(finite(m.entity.scale.number(h.scope())))
	}
	for k, along := range m.entity.stretch {
		if along != nil {
			scale[k] *= finite(along.number(h.scope()))
		}
	}
	for _, w := range m.entity.renderers {
		if w.weight != nil && !w.weight.eval(h.scope()).truth() {
			continue
		}
		rc := m.assets.renderers[w.name]
		if rc == nil {
			m.problem("render controller %s not found, so the plain one draws it", w.name)
			rc = plainRenderer
		}
		h.renderer = rc
		geoID := rc.geometry.eval(h.scope())
		g := m.geometryOf(geoID.s)
		if g == nil {
			m.problem("geometry %q from %s not found", geoID.s, rc.id)
			continue
		}
		texture := ""
		if len(rc.textures) > 0 {
			texture = rc.textures[0].eval(h.scope()).s
		}
		var layers2 []string
		materials := make([]material, len(g.bones))
		pose := m.posed(g, h)
		h.renderer = rc
		plain := materialOpaque
		if len(rc.materials) == 0 {
			plain = materialOf(h.resource("material", "default").s)
		}
		dyed := false
		for i, b := range g.bones {
			materials[i] = plain
			for _, p := range rc.materials {
				if globMatch(p.glob, b.name) {
					name := p.expr.eval(h.scope()).s
					materials[i], dyed = materialOf(name), strings.HasPrefix(strings.ToLower(name), "armor_leather")
				}
			}
			for _, p := range rc.visibility {
				if globMatch(p.glob, b.name) {
					pose[i].hidden = !p.expr.eval(h.scope()).truth()
				}
			}
		}
		if len(rc.textures) > 1 {
			for _, more := range rc.textures[1:] {
				if layer := more.eval(h.scope()).s; layer != "" && len(layers2) < 4 {
					layers2 = append(layers2, layer)
				}
			}
		}
		t := tint{color: [4]float64{1, 1, 1, 0}}
		eval := func(source *[4]*molang) [4]float64 {
			var out [4]float64
			for k, c := range source {
				out[k] = math.Max(0, math.Min(1, c.number(h.scope())))
			}
			return out
		}
		if rc.color != nil {
			t.color, t.set = eval(rc.color), true
		}
		layers := []*[4]*molang{rc.overlay}
		if h.a.onFire {
			layers = append(layers, rc.fire)
		}
		for _, layer := range layers {
			if layer != nil {
				t.overlays, t.set = append(t.overlays, eval(layer)), true
			}
		}
		if h.a.hurt > 0 && !rc.noHurt {
			hurt := defaultHurtColor
			if rc.hurt != nil {
				hurt = eval(rc.hurt)
			}
			t.overlays, t.set = append(t.overlays, hurt), true
		}
		uv := uvAnim{scale: [2]float64{1, 1}}
		for k := range 2 {
			if rc.uvOffset[k] != nil {
				uv.offset[k], uv.set = rc.uvOffset[k].number(h.scope()), true
			}
			if rc.uvScale[k] != nil {
				uv.scale[k], uv.set = rc.uvScale[k].number(h.scope()), true
			}
		}
		out = append(out, renderedModel{renderer: rc.id, geometry: g, texture: texture, pose: pose, materials: materials, scale: scale, tint: t, uvAnim: uv, layers: layers2, lit: !rc.unlit, dyed: dyed})
	}
	h.renderer = nil
	return out
}

// Place the current pose in the world. Bone shading only depends on the
// final normals, so it is the same live and in replay.
func (m *animator) place(position vec, yaw float32, scale float64) (posedModel, error) {
	var out posedModel
	out.landmarks = map[string]vec{}
	if len(m.pose) == 0 {
		return out, fmt.Errorf("no render controller produced a model for %s", m.entity.id)
	}
	for _, r := range m.pose {
		im, err := m.textureOf(r.texture)
		if err != nil {
			m.problem("%v", err)
			return out, err
		}
		im = r.tint.apply(im)
		world := entityMatrix(position, float64(yaw), scale).Mul4(mgl64.Scale3D(r.scale[0], r.scale[1], r.scale[2]))
		tex := len(out.textures)
		out.textures = append(out.textures, im)
		bones := r.geometry.boneMatrices(r.pose)
		p := r.geometry.poseBones(world, bones, r.pose, tex, im, r.materials, .4)
		m.standUp(&p, r, world, bones, tex, im)
		if r.uvAnim.set {
			size := [2]float64{float64(im.Rect.Dx()), float64(im.Rect.Dy())}
			for i := range p.quads {
				for k := range 4 {
					for j := range 2 {
						uv := float64(p.quads[i].uv[k][j])
						p.quads[i].uv[k][j] = float32(uv*r.uvAnim.scale[j] + r.uvAnim.offset[j]*size[j])
					}
				}
			}
		}
		if !r.lit {
			for i := range p.quads {
				p.quads[i].bright = true
			}
		}
		out.quads = append(out.quads, p.quads...)
		for _, layer := range r.layers {
			over, err := m.assets.texture(layer)
			if err != nil {
				m.problem("%v", err)
				continue
			}
			out.textures = append(out.textures, over)
			for _, q := range p.quads {
				q.texture, q.cutout, q.blend = len(out.textures)-1, false, true
				// Just in front of the texture below.
				for k := range q.corners {
					q.corners[k] = q.corners[k].Add(q.normal.Mul(.002))
				}
				out.quads = append(out.quads, q)
			}
		}
		maps.Copy(out.landmarks, p.landmarks)
		if len(p.facing) > 0 && out.facing == nil {
			out.facing = map[string]vec{}
		}
		maps.Copy(out.facing, p.facing)
	}
	return out, nil
}
