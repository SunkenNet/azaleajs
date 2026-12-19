package bedrock

import (
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
)

// Particle variables seed the shared MoLang scope for each particle.
type variables struct{ age, r1, r2 float64 }

func (v variables) scope() *scope {
	return &scope{variables: map[string]value{"particle_age": num(v.age), "particle_random_1": num(v.r1), "particle_random_2": num(v.r2)}}
}

type effect struct {
	Rate struct {
		Count int `json:"num_particles"`
	} `json:"minecraft:emitter_rate_instant"`
	Life struct {
		Seconds float64 `json:"max_lifetime"`
	} `json:"minecraft:particle_lifetime_expression"`
	Motion struct {
		Position [3]*molang `json:"relative_position"`
	} `json:"minecraft:particle_motion_parametric"`
	Billboard struct{ Size [2]*molang }  `json:"minecraft:particle_appearance_billboard"`
	Tint      struct{ Color [4]*molang } `json:"minecraft:particle_appearance_tinting"`
	Local     struct {
		Position bool `json:"position"`
	} `json:"minecraft:emitter_local_space"`
}
type emitter struct {
	id, start uint64
	name      string
	origin    vec
	program   effect
	seeds     []variables
	// Variables set by the emitter's pre_effect_script, read by its
	// particles' expressions.
	vars map[string]value
	// An emitter bound to an actor follows it (and its locator, if any)
	// when its particles live in the emitter's local space.
	bound   bool
	actor   uint64
	locator string
}

func (a *emitter) scope(v variables) *scope {
	s := v.scope()
	for k, val := range a.vars {
		if _, builtin := s.variables[k]; !builtin {
			s.variables[k] = val
		}
	}
	return s
}

type effects struct {
	programs map[string]effect
	active   []emitter
	next     uint64
	dropped  int
}

func (e *effects) load(data []byte) error {
	var file struct {
		Particle struct {
			Description struct{ Identifier string }
			Components  effect
		} `json:"particle_effect"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	p := file.Particle.Components
	if p.Rate.Count < 1 || p.Rate.Count > 4096 || p.Life.Seconds <= 0 || file.Particle.Description.Identifier == "" {
		return fmt.Errorf("expected instant emitter with a positive lifetime")
	}
	e.programs[file.Particle.Description.Identifier] = p
	return nil
}
func loadEffects(files map[string][]byte) effects {
	e := effects{programs: map[string]effect{}}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if !strings.HasPrefix(name, "particles/") || !strings.HasSuffix(name, ".json") {
			continue
		}
		if err := e.load(files[name]); err != nil {
			log.Printf("%s: %v", name, err)
		}
	}
	log.Printf("loaded %d effects", len(e.programs))
	return e
}
func (e *effects) emit(name string, origin vec, tick uint64) *emitter {
	p, ok := e.programs[name]
	if !ok {
		log.Printf("unavailable effect %s", name)
		return nil
	}
	count := p.Rate.Count
	for _, a := range e.active {
		count += len(a.seeds)
	}
	if count > 8192 {
		e.dropped += p.Rate.Count
		return nil
	}
	e.next++
	rng := rand.New(rand.NewPCG(42, e.next))
	a := emitter{id: e.next, start: tick, name: name, origin: origin, program: p, seeds: make([]variables, p.Rate.Count)}
	for i := range a.seeds {
		a.seeds[i] = variables{0, rng.Float64(), rng.Float64()}
	}
	e.active = append(e.active, a)
	return &e.active[len(e.active)-1]
}
func (a *emitter) age(tick uint64) float64 { return float64(tick-a.start) / 20 }
func (e *effects) expire(tick uint64) {
	live := e.active[:0]
	for _, a := range e.active {
		if a.age(tick) < a.program.Life.Seconds {
			live = append(live, a)
		}
	}
	e.active = live
}
func (a *emitter) point(i int, tick uint64) (vec, variables) {
	v := a.seeds[i]
	v.age = a.age(tick)
	p := a.origin
	for j, f := range a.program.Motion.Position {
		if f != nil {
			p[j] += float32(f.number(a.scope(v)))
		}
	}
	return p, v
}
func (e *effects) particles(tick uint64) object {
	list := []object{}
	live := 0
	for _, a := range e.active {
		sample := make([]vec, min(4, len(a.seeds)))
		for i := range sample {
			sample[i], _ = a.point(i, tick)
		}
		list = append(list, object{"effect": a.name, "id": a.id, "position": a.origin, "age": a.age(tick), "count": len(a.seeds), "sample": sample})
		live += len(a.seeds)
	}
	return object{"frame": tick, "live": live, "instances": live, "emitters": list, "dropped": e.dropped}
}
