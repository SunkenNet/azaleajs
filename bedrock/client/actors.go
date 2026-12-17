package main

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Synced entity properties are sent by index. SyncActorProperty lists each
// entity type's properties in index order.
type propertyDef struct {
	name string
	kind int32
	enum []string
}

func parsePropertyDefs(data map[string]any) (string, []propertyDef) {
	kind, _ := data["type"].(string)
	list, _ := data["properties"].([]any)
	var defs []propertyDef
	for _, raw := range list {
		m, _ := raw.(map[string]any)
		name, _ := m["name"].(string)
		d := propertyDef{name: strings.ToLower(name)}
		switch t := m["type"].(type) {
		case int32:
			d.kind = t
		case int64:
			d.kind = int32(t)
		}
		if values, ok := m["enum"].([]any); ok {
			for _, v := range values {
				s, _ := v.(string)
				d.enum = append(d.enum, s)
			}
		}
		defs = append(defs, d)
	}
	return kind, defs
}

func (a *actor) properties(p protocol.EntityProperties, defs []propertyDef) {
	if a.Properties == nil {
		a.Properties = map[string]any{}
	}
	for _, ip := range p.IntegerProperties {
		if int(ip.Index) >= len(defs) {
			continue
		}
		d := defs[ip.Index]
		switch {
		case d.kind == 2:
			a.Properties[d.name] = ip.Value != 0
		case d.kind == 3 && int(ip.Value) < len(d.enum) && ip.Value >= 0:
			a.Properties[d.name] = d.enum[ip.Value]
		default:
			a.Properties[d.name] = float64(ip.Value)
		}
	}
	for _, fp := range p.FloatProperties {
		if int(fp.Index) < len(defs) {
			a.Properties[defs[fp.Index].name] = float64(fp.Value)
		}
	}
}

func propertyValues(props map[string]any) map[string]value {
	out := make(map[string]value, len(props))
	for k, v := range props {
		switch x := v.(type) {
		case float64:
			out[k] = num(x)
		case bool:
			out[k] = boolean(x)
		case string:
			out[k] = text(x)
		}
	}
	return out
}

type cameraPose struct {
	Position   vec
	Yaw, Pitch float32
}

func (s *session) cameraInstruction(p *packet.CameraInstruction) {
	if clear, ok := p.Clear.Value(); ok && clear {
		s.freeCamera = nil
	}
	set, ok := p.Set.Value()
	if !ok {
		return
	}
	pose := cameraPose{Position: s.pos, Yaw: s.yaw, Pitch: s.pitch}
	if s.freeCamera != nil {
		pose = *s.freeCamera
	}
	if pos, ok := set.Position.Value(); ok {
		pose.Position = pos
	}
	if r, ok := set.Rotation.Value(); ok {
		pose.Pitch, pose.Yaw = r[0], r[1]
	}
	if f, ok := set.Facing.Value(); ok {
		d := f.Sub(pose.Position)
		pose.Yaw = float32(-math.Atan2(float64(d[0]), float64(d[2])) * 180 / math.Pi)
		pose.Pitch = float32(-math.Atan2(float64(d[1]), math.Hypot(float64(d[0]), float64(d[2]))) * 180 / math.Pi)
	}
	s.freeCamera = &pose
}

// The view the renderer uses: a free camera set by the server, else the eyes.
func (s *session) eye() (vec, float32, float32) {
	if c := s.freeCamera; c != nil {
		return c.Position, c.Yaw, c.Pitch
	}
	return s.pos, s.yaw, s.pitch
}

type modelInfo struct {
	Entity      string                    `json:"entity"`
	Renderers   []string                  `json:"render_controllers"`
	Geometry    []string                  `json:"geometry"`
	Textures    []string                  `json:"textures"`
	Sources     []string                  `json:"texture_packs"`
	Controllers map[string]controllerInfo `json:"controllers"`
	Animations  []animationInfo           `json:"animations"`
	Variables   map[string]any            `json:"variables"`
	Landmarks   map[string]vec            `json:"landmarks"`
	Facing      map[string]vec            `json:"locator_facing,omitempty"`
	Quads       int                       `json:"quads"`
	Events      []firedEvent              `json:"events,omitempty"`
	Fallback    string                    `json:"fallback,omitempty"`
	Problems    []string                  `json:"problems,omitempty"`
}

type controllerInfo struct {
	State    string  `json:"state"`
	Time     float64 `json:"time"`
	Entered  int     `json:"entered"`
	Blending string  `json:"blending_from,omitempty"`
}

type animationInfo struct {
	Name   string  `json:"name"`
	Time   float64 `json:"time"`
	Weight float64 `json:"weight"`
}

func round3(f float64) float64 { return math.Round(f*1000) / 1000 }

func (s *session) actorView(a *actor) *actorView {
	v := &actorView{variant: a.Variant, markVariant: a.MarkVariant, skin: a.Skin, properties: propertyValues(a.Properties),
		yaw: a.Yaw, position: a.Position, scale: a.scale(), time: float64(s.tick) / 20, day: float64(((s.dayTime%24000)+24000)%24000) / 24000,
		onFire: a.flags&(1<<protocol.EntityDataFlagOnFire) != 0}
	if a.hurtUntil > s.tick {
		v.hurt = int(a.hurtUntil - s.tick)
	}
	if a.Health != nil {
		v.health, v.maxHealth = float64(*a.Health), float64(*a.Health)
	}
	return v
}

func (a *actor) scale() float64 {
	if a.Scale <= 0 {
		return 1
	}
	return float64(a.Scale)
}

// The game eases a mob toward each new network position over three ticks
// rather than snapping to it.
const lerpSteps = 3

func (a *actor) smoothed() (vec, float32) {
	if !a.placed {
		a.shown, a.target, a.shownYaw, a.targetYaw, a.placed = a.Position, a.Position, a.Yaw, a.Yaw, true
	}
	if a.Position != a.target || a.Yaw != a.targetYaw {
		a.target, a.targetYaw, a.lerp = a.Position, a.Yaw, lerpSteps
	}
	if a.lerp > 0 {
		a.shown = a.shown.Add(a.target.Sub(a.shown).Mul(1 / float32(a.lerp)))
		turn := float32(wrapDegrees(float64(a.targetYaw - a.shownYaw)))
		a.shownYaw += turn / float32(a.lerp)
		a.lerp--
	}
	return a.shown, a.shownYaw
}

// Advance every modelled actor by one tick and place it in the world.
func (s *session) animateActors() {
	if s.assets == nil {
		return
	}
	// Every modelled actor's view first, so MoLang can reach other actors
	// through get_nearby_entities and ->. Actors tick in id order.
	world := &actorWorld{views: map[uint64]*actorView{}, animators: map[uint64]*animator{}}
	ids := sortedActorIDs(s.actors)
	for _, id := range ids {
		a := s.actors[id]
		a.posed = nil
		def := s.assets.entities[a.Kind]
		if def == nil {
			if a.Kind != "minecraft:player" {
				a.Model = &modelInfo{Fallback: "no client entity for " + a.Kind}
			}
			continue
		}
		if a.animator == nil {
			a.animator = newAnimator(def, s.assets, uint64(a.unique))
			a.animator.play = func(name string, f soundFile, def *soundDefinition) bool {
				return s.playSound(a, name, f, def)
			}
		}
		view := s.actorView(a)
		view.id, view.kind, view.world = id, a.Kind, world
		world.views[id], world.animators[id] = view, a.animator
		world.order = append(world.order, id)
	}
	for _, id := range world.order {
		a := s.actors[id]
		a.animator.tick(world.views[id])
		position, yaw := a.smoothed()
		posed, err := a.animator.place(position, yaw, a.scale())
		anchor := func(locator string) vec {
			if origin, ok := posed.landmarks[locator]; ok && err == nil {
				return origin
			}
			return position
		}
		for i := range s.active {
			if e := &s.active[i]; e.bound && e.actor == id && e.program.Local.Position {
				e.origin = anchor(e.locator)
			}
		}
		for _, e := range a.animator.emits {
			if em := s.emit(e.effect, anchor(e.locator), s.tick); em != nil {
				em.vars, em.bound, em.actor, em.locator = e.vars, e.bind, id, e.locator
			}
		}
		a.animator.emits = nil
		info := a.animator.info()
		if err != nil {
			info.Fallback = err.Error()
		} else {
			a.posed = &posed
			info.Landmarks = posed.landmarks
			info.Facing = posed.facing
			info.Quads = len(posed.quads)
		}
		a.Model = info
	}
}

func sortedActorIDs(actors map[uint64]*actor) []uint64 {
	ids := make([]uint64, 0, len(actors))
	for id := range actors {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (m *animator) info() *modelInfo {
	info := &modelInfo{Entity: m.entity.id, Controllers: map[string]controllerInfo{}, Variables: map[string]any{}}
	for _, r := range m.pose {
		info.Renderers = append(info.Renderers, r.renderer)
		info.Geometry = append(info.Geometry, r.geometry.id)
		info.Textures = append(info.Textures, r.texture)
		file, _ := m.assets.textureFile(strings.ToLower(strings.TrimSuffix(r.texture, ".png")))
		info.Sources = append(info.Sources, m.assets.origin[file])
	}
	for alias, run := range m.controllers {
		c := controllerInfo{State: run.state, Time: round3(run.time), Entered: run.entered}
		if run.previous != nil {
			c.Blending = run.previous.state
		}
		info.Controllers[alias] = c
	}
	for _, c := range m.contributions() {
		info.Animations = append(info.Animations, animationInfo{c.an.id, round3(c.elapsed), round3(c.weight)})
	}
	for k, v := range m.vars {
		if v.str {
			info.Variables[k] = v.s
		} else {
			info.Variables[k] = v.n
		}
	}
	info.Events = append([]firedEvent(nil), m.fired...)
	for p := range m.problems {
		info.Problems = append(info.Problems, p)
	}
	sort.Strings(info.Problems)
	return info
}

// Pixel coverage and landmark visibility for each actor in a rendered frame.
type actorShot struct {
	ID        uint64                  `json:"runtime_id"`
	Kind      string                  `json:"type"`
	Pixels    int                     `json:"pixels"`
	Bounds    []int                   `json:"bounds,omitempty"`
	Model     bool                    `json:"model"`
	Landmarks map[string]landmarkShot `json:"landmarks,omitempty"`
}

type landmarkShot struct {
	X       float32 `json:"x"`
	Y       float32 `json:"y"`
	Visible bool    `json:"visible"`
	Color   [3]int  `json:"color"`
}

func (l landmarkShot) String() string { return fmt.Sprintf("(%.1f,%.1f %t)", l.X, l.Y, l.Visible) }

// playSound mixes a pack sound at the actor, attenuated by its distance from
// the camera.
func (s *session) playSound(a *actor, name string, f soundFile, def *soundDefinition) bool {
	samples, err := s.assets.soundPCM(f.name)
	if err != nil {
		a.animator.problem("%v", err)
		return false
	}
	eye, _, _ := s.eye()
	position, _ := a.smoothed()
	gain := f.volume * falloff(float64(eye.Sub(position).Len()), def.minDist, def.maxDist)
	return s.audio.play(name, samples, f.pitch, gain)
}
