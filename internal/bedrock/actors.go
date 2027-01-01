package bedrock

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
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
	for _, raw := range list[:min(len(list), 1024)] {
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
		a.Properties[defs[ip.Index].name] = defs[ip.Index].integer(ip.Value)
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
	v := &actorView{actor: a, s: s, variant: a.Variant, markVariant: a.MarkVariant, skin: a.Skin, properties: propertyValues(s.propertiesOf(a)),
		yaw: a.Yaw, position: a.Position, scale: a.scale(), time: float64(s.tick) / 20, onGround: a.OnGround,
		onFire: a.flags&(1<<protocol.EntityDataFlagOnFire) != 0}
	if a == s.own {
		v.yaw, v.position, v.onGround = s.yaw, s.feetOf(a), s.ground
	}
	if a.hurtUntil > s.tick {
		v.hurt = int(a.hurtUntil - s.tick)
	}
	if a.Health != nil {
		v.health, v.maxHealth = float64(*a.Health), float64(*a.Health)
		if a.MaxHealth != nil && *a.MaxHealth > 0 {
			v.maxHealth = float64(*a.MaxHealth)
		}
	}
	return v
}

// propertiesOf are an entity's properties with what the server replaces for
// this client alone.
func (s *session) propertiesOf(a *actor) map[string]any {
	if len(a.overrides) == 0 {
		return a.Properties
	}
	out := maps.Clone(a.Properties)
	if out == nil {
		out = map[string]any{}
	}
	defs := s.propertyDefs[a.Kind]
	for i, v := range a.overrides {
		if int(i) >= len(defs) {
			continue
		}
		if n, ok := v.(int32); ok {
			out[defs[i].name] = defs[i].integer(n)
		} else if f, ok := v.(float32); ok {
			out[defs[i].name] = finite(float64(f))
		}
	}
	return out
}

func (d propertyDef) integer(n int32) any {
	switch {
	case d.kind == 2:
		return n != 0
	case d.kind == 3 && n >= 0 && int(n) < len(d.enum):
		return d.enum[n]
	}
	return float64(n)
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
	own := s.self()
	own.Pitch = s.pitch
	everyone := make([]*actor, 0, len(ids)+1)
	for _, id := range ids {
		everyone = append(everyone, s.actors[id])
	}
	everyone = append(everyone, own)
	for _, a := range everyone {
		a.posed = nil
		def := s.assets.entities[a.Kind]
		if def == nil {
			a.Model = nil
			if !drawnWithoutPack[a.Kind] {
				a.Model = &modelInfo{Fallback: "no client entity for " + a.Kind}
			}
			if a.Kind == "minecraft:player" {
				def = playerEntity
			} else {
				continue
			}
		}
		if a.animator == nil || a.animator.entity != def {
			a.animator = newAnimator(def, s.assets, uint64(a.unique))
			a.animator.play = func(name string, f soundFile, def *soundDefinition) bool {
				return s.playSound(a, name, f, def)
			}
			for i := range a.Played {
				a.animator.view = s.actorView(a)
				a.animator.playOn(&a.Played[i])
			}
		}
		view := s.actorView(a)
		view.id, view.kind, view.world = a.ID, a.Kind, world
		world.views[a.ID], world.animators[a.ID] = view, a.animator
		if a != own || s.data.EntityRuntimeID != 0 {
			world.order = append(world.order, a.ID)
		}
	}
	for _, a := range everyone {
		if a != own {
			s.moveShown(a)
		}
	}
	for _, a := range everyone {
		view := world.views[a.ID]
		if view == nil {
			s.followEmitters(a, nil)
			continue
		}
		if a.Kind == "minecraft:player" {
			s.playerVariables(a)
		}
		a.animator.tick(view)
		if a.Kind == "minecraft:player" {
			s.standing(a)
		}
		a.Played = a.animator.playedView(a.Played)
		if a == own && s.freeCamera == nil && a.animator.entity == playerEntity {
			// Nobody sees the own body, and its hand is drawn another way.
			a.animator.emits = nil
			s.followEmitters(a, nil)
			s.holdItems(a, view)
			continue
		}
		position, yaw := s.feetOf(a), a.shownYaw
		if a == own {
			yaw = s.yaw
		}
		posed, err := a.animator.place(position, yaw, a.scale())
		s.followEmitters(a, posed.landmarks)
		for _, e := range a.animator.emits {
			at := position
			if origin, ok := posed.landmarks[e.locator]; ok && err == nil {
				at = origin
			}
			s.emitWith(e.effect, at, func(em *emitter) {
				em.vars, em.bound, em.actor, em.locator = e.vars, e.bind, a.ID, e.locator
			})
		}
		a.animator.emits = nil
		if a.animator.entity == playerEntity {
			if err == nil {
				a.posed = &posed
			}
			s.holdItems(a, view)
			continue
		}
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
		s.holdItems(a, view)
	}
}

// moveShown eases an entity toward where the server has it, or onto its seat.
func (s *session) moveShown(a *actor) {
	if at, yaw, ok := s.seat(a); ok {
		seat := at
		a.Seat = &seat
		a.shown, a.target, a.placed, a.lerp = at, a.Position, true, 0
		if a.meta[protocol.EntityDataKeySeatLockPassengerRotation] != nil || a.block != nil {
			a.Yaw = yaw
		}
		a.shownYaw, a.targetYaw = a.Yaw, a.Yaw
		return
	}
	a.Seat = nil
	if taker := s.actorOrSelf(a.takenBy); a.takenBy != 0 && taker != nil {
		// An item that is picked up flies to whoever takes it.
		t := float32(min(3, s.tick-a.takenAt)) / 3
		to := s.feetOf(taker).Add(vec{0, taker.Height / 2, 0})
		a.shown = a.Position.Add(to.Sub(a.Position).Mul(t))
		return
	}
	a.smoothed()
}

func (s *session) followEmitters(a *actor, landmarks map[string]vec) {
	feet := s.feetOf(a)
	for _, e := range s.active {
		if !e.bound || e.actor != a.ID {
			continue
		}
		at := feet.Add(e.offset)
		if e.locator != "" {
			if origin, ok := landmarks[e.locator]; ok {
				at = origin
			}
			if a.posed != nil {
				if d, ok := a.posed.facing[e.locator]; ok {
					yaw, pitch := aimAt(vec{}, d)
					e.turn = entityTurn(yaw, pitch)
					e.turned = true
				}
			}
		} else if e.program.local.Rotation {
			yaw := a.shownYaw
			if a == s.own {
				yaw = s.yaw
			}
			e.turn, e.turned = entityTurn(yaw, 0), true
		}
		e.motion = at.Sub(e.origin).Mul(20)
		// Without local space an emitter still starts new particles there.
		e.origin = at
	}
}

func sortedActorIDs(actors map[uint64]*actor) []uint64 {
	ids := make([]uint64, 0, len(actors))
	for id := range actors {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (m *animator) info() *modelInfo {
	info := &modelInfo{Entity: m.entity.id, Controllers: map[string]controllerInfo{}, Variables: map[string]any{}}
	for _, r := range m.played {
		info.Animations = append(info.Animations, animationInfo{r.name, r.seconds(), round3(r.weight())})
	}
	for _, r := range m.pose {
		info.Renderers = append(info.Renderers, r.renderer)
		info.Geometry = append(info.Geometry, r.geometry.id)
		if r.texture == skinResource {
			info.Textures, info.Sources = append(info.Textures, "skin"), append(info.Sources, "the player")
			continue
		}
		info.Textures = append(info.Textures, r.texture)
		file, _ := m.assets.packFile(strings.ToLower(strings.TrimSuffix(r.texture, ".png")), ".png", ".tga")
		info.Sources = append(info.Sources, m.assets.origin[file])
	}
	for alias, run := range m.controllers {
		c := controllerInfo{State: run.state, Time: round3(run.time), Entered: run.entered}
		if run.previous != nil {
			c.Blending = run.previous.state
		}
		info.Controllers[alias] = c
	}
	played := m.played
	m.played = nil
	for _, c := range m.contributions() {
		info.Animations = append(info.Animations, animationInfo{c.an.id, round3(c.elapsed), round3(c.weight)})
	}
	m.played = played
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
	slices.Sort(info.Problems)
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
	position := s.feetOf(a)
	s.remember(name, "animation", position, object{"file": f.name, "actor": a.ID})
	gain := f.volume * falloff(float64(eye.Sub(position).Len()), def.minDist, def.maxDist)
	return s.audio.play(name, samples, f.pitch, gain)
}
