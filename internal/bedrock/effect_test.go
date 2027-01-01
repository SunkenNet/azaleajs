package bedrock

import (
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// effectFile is an effect with these components and, if given, more beside them.
func effectFile(id, components string, more ...string) []byte {
	extra := ""
	for _, m := range more {
		extra += "," + m
	}
	if !strings.Contains(components, "appearance_billboard") {
		components += `,"minecraft:particle_appearance_billboard":{"size":[0.06,0.06],"facing_camera_mode":"lookat_xyz","uv":{"uv":[0,0],"uv_size":[1,1]}}`
	}
	return []byte(`{"format_version":"1.10.0","particle_effect":{"description":{"identifier":"` + id + `","basic_render_parameters":{"material":"particles_alpha","texture":"textures/particle/dot"}}` +
		extra + `,"components":{` + strings.TrimPrefix(components, ",") + `}}}`)
}

var dotTexture = pngBytes(drawn(8, 8, func(x, y int) color.NRGBA {
	if dx, dy := float64(x)-3.5, float64(y)-3.5; dx*dx+dy*dy < 14 {
		return opaque(0xffffff)
	}
	return color.NRGBA{}
}))

func effectSession(t *testing.T, effects map[string][]byte) *session {
	t.Helper()
	files := map[string][]byte{"textures/particle/dot.png": dotTexture}
	for name, data := range effects {
		if strings.Contains(name, "/") {
			files[name] = data
			continue
		}
		files["particles/"+name+".json"] = data
	}
	s, _ := joinedSession(t, files, nil)
	for id, why := range s.broken {
		t.Errorf("%s: %s", id, why)
	}
	land(s, 2)
	return s
}

const forever = `"minecraft:emitter_lifetime_once":{"active_time":60},"minecraft:particle_lifetime_expression":{"max_lifetime":60}`

func TestEmitterShapes(t *testing.T) {
	shapes := map[string]string{
		"point":  `"minecraft:emitter_shape_point":{"offset":[0,1,0]}`,
		"sphere": `"minecraft:emitter_shape_sphere":{"radius":0.8,"surface_only":true,"offset":[0,1,0]}`,
		"box":    `"minecraft:emitter_shape_box":{"half_dimensions":[0.8,0.5,0.3],"surface_only":true,"offset":[0,1,0]}`,
		"disc":   `"minecraft:emitter_shape_disc":{"radius":0.9,"plane_normal":[0,1,1],"offset":[0,1,0]}`,
		"aabb":   `"minecraft:emitter_shape_entity_aabb":{"surface_only":true}`,
		"custom": `"minecraft:emitter_shape_custom":{"offset":["0.8*math.cos(v.particle_random_1*360)","0.3+1.4*v.particle_random_1","0.8*math.sin(v.particle_random_1*360)"]}`,
	}
	names := []string{"point", "sphere", "box", "disc", "aabb", "custom"}
	files := map[string][]byte{}
	for i, name := range names {
		tint := fmt.Sprintf(`"minecraft:particle_appearance_tinting":{"color":"#ff%s"}`, []string{"ffffff", "ff6060", "60ff60", "60a0ff", "ffe040", "e070ff"}[i])
		files[name] = effectFile("test:"+name, shapes[name]+","+forever+`,"minecraft:emitter_rate_instant":{"num_particles":400},`+tint)
	}
	s := effectSession(t, files)
	fillBlocks(t, s, [3]int{-10, 3, -6}, [3]int{10, 3, 6}, "minecraft:stone", nil)
	pig := spawnActor(s, 7, "minecraft:pig", vec{-3.5, 4, 0}, 0)
	pig.Width, pig.Height, pig.unique = 1.2, 1.8, 7
	for i, name := range names {
		at, unique := vec{float32(6 - i*3), 4, 0}, int64(-1)
		if name == "aabb" {
			at, unique = vec{}, 7
		}
		if err := s.receive(&packet.SpawnParticleEffect{EntityUniqueID: unique, Position: at, ParticleName: "test:" + name}); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.problemList) > 0 || len(s.active) != len(names) {
		t.Fatal(s.problemList, len(s.active))
	}
	for i, name := range names {
		e := s.active[i]
		if len(e.particles) != 400 {
			t.Fatalf("%s: %d particles", name, len(e.particles))
		}
		spread := 0.0
		for _, x := range e.particles {
			p := x.position.Sub(e.origin)
			if name != "aabb" && name != "custom" {
				p = p.Sub(vec{0, 1, 0})
			}
			a := [3]float64{math.Abs(float64(p[0])), math.Abs(float64(p[1])), math.Abs(float64(p[2]))}
			spread += float64(p.Len())
			ok := true
			switch name {
			case "point":
				ok = p.Len() < 1e-5
			case "sphere":
				ok = math.Abs(float64(p.Len())-.8) < 1e-4
			case "box":
				on := func(v, h float64) bool { return math.Abs(v-h) < 1e-4 }
				ok = a[0] <= .8001 && a[1] <= .5001 && a[2] <= .3001 && (on(a[0], .8) || on(a[1], .5) || on(a[2], .3))
			case "disc":
				ok = math.Abs(float64(p[1]+p[2])) < 1e-4 && p.Len() <= .9001
			case "aabb":
				ok = a[0] <= .6001 && a[2] <= .6001 && p[1] >= -1e-4 && p[1] <= 1.8001
			case "custom":
				ok = math.Abs(math.Hypot(a[0], a[2])-.8) < 1e-4
			}
			if !ok {
				t.Fatalf("%s: a particle at %v", name, p)
			}
		}
		if name != "point" && spread/400 < .3 {
			t.Errorf("%s: the particles are all near the middle", name)
		}
	}
	delete(s.actors, 7)
	im, _ := s.renderAtSize(vec{-1, 6.5, -9}, vec{-1, 4.9, 0}, 960, 540)
	picture(t, "particles-emitter-shapes", im)
}

func TestParticleMotion(t *testing.T) {
	one := `"minecraft:emitter_rate_instant":{"num_particles":1},` + forever
	s := effectSession(t, map[string][]byte{
		"fall": effectFile("test:fall", one+`,"minecraft:particle_initial_speed":[3,0,0],"minecraft:particle_motion_dynamic":{"linear_acceleration":[0,-4,0]}`),
		"drag": effectFile("test:drag", one+`,"minecraft:particle_initial_speed":[6,0,0],"minecraft:particle_motion_dynamic":{"linear_drag_coefficient":2},"minecraft:particle_initial_spin":{"rotation":10,"rotation_rate":90}`),
		"bounce": effectFile("test:bounce", one+`,"minecraft:particle_motion_dynamic":{"linear_acceleration":[0,-10,0]},
			"minecraft:particle_motion_collision":{"collision_radius":0.1,"coefficient_of_restitution":0.5,"collision_drag":1}`),
		"land":  effectFile("test:land", one+`,"minecraft:particle_motion_dynamic":{"linear_acceleration":[0,-10,0]},"minecraft:particle_motion_collision":{"collision_radius":0.1,"expire_on_contact":true}`),
		"plane": effectFile("test:plane", one+`,"minecraft:particle_initial_speed":[1,0,0],"minecraft:particle_kill_plane":[1,0,0,-0.52]`),
		"sink":  effectFile("test:sink", one+`,"minecraft:particle_initial_speed":[0,-1,0],"minecraft:particle_expire_if_in_blocks":["minecraft:stone"]`),
		"fish":  effectFile("test:fish", one+`,"minecraft:particle_initial_speed":[0,1,0],"minecraft:particle_expire_if_not_in_blocks":["minecraft:water"]`),
		"ring":  effectFile("test:ring", one+`,"minecraft:particle_motion_parametric":{"relative_position":["math.cos(v.particle_age*90)","math.sin(v.particle_age*90)",0],"rotation":"v.particle_age*30"}`),
	})
	fillBlocks(t, s, [3]int{-4, 3, -4}, [3]int{4, 3, 4}, "minecraft:stone", nil)
	fillBlocks(t, s, [3]int{0, 4, 0}, [3]int{0, 5, 0}, "minecraft:water", nil)
	at := map[string]vec{"fall": {0, 20, 0}, "drag": {0, 20, 0}, "bounce": {2.5, 5, .5}, "land": {2.5, 5, .5}, "plane": {0, 20, 0}, "sink": {2.5, 4.52, .5}, "fish": {.5, 4.5, .5}, "ring": {0, 20, 0}}
	emitters := map[string]*emitter{}
	for name, p := range at {
		emitters[name] = s.emit("test:"+name, p)
	}
	stepTicks(s, 10)
	ten := func(name string) vec { return emitters[name].particles[0].position.Sub(at[name]) }
	if p := ten("fall"); !near(p, vec{1.5, -.5, 0}, 1e-4) {
		t.Error("half a second of falling", p)
	}
	if p, want := ten("drag"), float32(3*(1-math.Exp(-1))); !near(p, vec{want, 0, 0}, 1e-3) {
		t.Error("drag", p, want)
	}
	if r := emitters["drag"].particles[0].rotation; math.Abs(r-55) > 1e-6 {
		t.Error("spin", r)
	}
	if p := ten("ring"); !near(p, vec{float32(math.Sqrt2 / 2), float32(math.Sqrt2 / 2), 0}, 1e-4) || math.Abs(emitters["ring"].particles[0].rotation-15) > 1e-6 {
		t.Error("parametric", p)
	}
	if n := len(emitters["plane"].particles); n != 1 {
		t.Error("before the plane")
	}
	stepTicks(s, 1)
	if n := len(emitters["plane"].particles); n != 0 {
		t.Error("the kill plane ends a particle that crosses it")
	}
	lowest, rising := float32(9), false
	before := emitters["bounce"].particles[0].position[1]
	for range 40 {
		stepTicks(s, 1)
		y := emitters["bounce"].particles[0].position[1]
		lowest, rising = min(lowest, y), rising || y > before+.01
		before = y
	}
	if lowest < 4.09 || lowest > 4.2 || !rising {
		t.Error("it bounces off the floor at its radius", lowest, rising)
	}
	for name, why := range map[string]string{"land": "ends on contact", "sink": "ends in stone", "fish": "ends out of water"} {
		if len(emitters[name].particles) != 0 {
			t.Error(name, why, emitters[name].particles[0].position)
		}
	}
}

func TestEmitterRatesAndLifetimes(t *testing.T) {
	short := `,"minecraft:particle_lifetime_expression":{"max_lifetime":0.5}`
	s := effectSession(t, map[string][]byte{
		"steady": effectFile("test:steady", `"minecraft:emitter_rate_steady":{"spawn_rate":40,"max_particles":1000},"minecraft:emitter_lifetime_once":{"active_time":1}`+short),
		"capped": effectFile("test:capped", `"minecraft:emitter_rate_steady":{"spawn_rate":1000,"max_particles":25},"minecraft:emitter_lifetime_looping":{"active_time":1}`+short),
		"loop":   effectFile("test:loop", `"minecraft:emitter_rate_instant":{"num_particles":3},"minecraft:emitter_lifetime_looping":{"active_time":0.5,"sleep_time":0.5}`+short),
		"gate": effectFile("test:gate", `"minecraft:emitter_rate_steady":{"spawn_rate":20,"max_particles":100},"minecraft:emitter_lifetime_expression":{"activation_expression":"v.emitter_age < 0.45","expiration_expression":"v.emitter_age > 2"}`+
			`,"minecraft:particle_lifetime_expression":{"max_lifetime":10}`),
		"brief": effectFile("test:brief", `"minecraft:emitter_rate_instant":{"num_particles":2},"minecraft:emitter_lifetime_expression":{"expiration_expression":1}`+short),
		"flag":  effectFile("test:flag", `"minecraft:emitter_rate_instant":{"num_particles":1},"minecraft:emitter_lifetime_once":{"active_time":9},"minecraft:particle_lifetime_expression":{"expiration_expression":"v.particle_age > 0.3"}`),
	})
	e := map[string]*emitter{}
	for _, name := range []string{"steady", "capped", "loop", "gate", "brief", "flag"} {
		e[name] = s.emit("test:"+name, vec{0, 5, 0})
	}
	if !e["brief"].finished || len(e["brief"].particles) != 2 {
		t.Error("an emitter that is over at once has its burst", len(e["brief"].particles))
	}
	stepTicks(s, 9)
	if n := len(e["steady"].particles); n != 18 {
		t.Error("40 a second for 9 ticks", n)
	}
	if n := len(e["capped"].particles); n != 25 {
		t.Error("the most at once", n)
	}
	if len(e["loop"].particles) != 3 || e["loop"].loops != 0 || len(e["gate"].particles) == 0 {
		t.Error("loop and gate")
	}
	if len(e["flag"].particles) != 0 {
		t.Error("expiration_expression")
	}
	stepTicks(s, 6)
	if len(e["loop"].particles) != 0 {
		t.Error("the loop sleeps")
	}
	held := len(e["gate"].particles)
	stepTicks(s, 6)
	if len(e["loop"].particles) != 3 || e["loop"].loops != 1 {
		t.Error("the loop starts again", len(e["loop"].particles), e["loop"].loops)
	}
	if n := len(e["gate"].particles); n != held || held != 9 {
		t.Error("the activation expression closed", held, n)
	}
	stepTicks(s, 12)
	if !e["steady"].finished || len(e["steady"].particles) != 0 {
		t.Error("the steady emitter is over")
	}
	stepTicks(s, 12)
	if !e["gate"].finished {
		t.Error("the expiration expression")
	}
}

func TestParticleCurvesTintsAndFlipbooks(t *testing.T) {
	curves := `"curves":{"variable.line":{"type":"linear","input":"v.particle_age","horizontal_range":1,"nodes":[0,10,0]},
		"variable.bez":{"type":"bezier","input":0.5,"horizontal_range":1,"nodes":[0,1,1,0]},
		"variable.cat":{"type":"catmull_rom","input":0.5,"horizontal_range":1,"nodes":[0,0,1,1]},
		"variable.chain":{"type":"bezier_chain","input":"v.particle_age","nodes":{"0":{"value":0,"slope":0},"0.5":{"value":4,"slope":0},"1":{"left_value":2,"right_value":7,"slope":0}}}}`
	s := effectSession(t, map[string][]byte{
		"all": effectFile("test:all", `"minecraft:emitter_initialization":{"creation_expression":"v.twice = 2;","per_update_expression":"v.count = (v.count ?? 0) + 1;"},
			"minecraft:particle_initialization":{"per_update_expression":"v.seen = (v.seen ?? 0) + v.twice;"},
			"minecraft:emitter_rate_instant":{"num_particles":1},`+forever+`,
			"minecraft:particle_appearance_billboard":{"size":["0.1 + v.line / 100",0.2],"facing_camera_mode":"rotate_xyz","uv":{"texture_width":64,"texture_height":32,
				"flipbook":{"base_UV":[8,0],"size_UV":[8,8],"step_UV":[8,0],"frames_per_second":4,"max_frame":3,"loop":true}}},
			"minecraft:particle_appearance_tinting":{"color":{"gradient":{"0.0":"#ffff0000","1.0":"#800000ff"},"interpolant":"v.particle_age"}}`, curves),
	})
	e := s.emit("test:all", vec{0, 5, 0})
	stepTicks(s, 5)
	x := e.particles[0]
	for name, want := range map[string]float64{"line": 5, "bez": .75, "cat": .5, "chain": 2} {
		if got := x.vars[name].n; math.Abs(got-want) > 1e-6 {
			t.Errorf("curve %s is %v at a quarter second, want %v", name, got, want)
		}
	}
	if e.vars["twice"].n != 2 || e.vars["count"].n != 6 || x.vars["seen"].n != 12 {
		t.Error("scripts of the emitter and the particle", e.vars, x.vars)
	}
	look := e.appearance(s, x)
	if math.Abs(look.size[0]-.15) > 1e-9 || look.size[1] != .2 {
		t.Error("size", look.size)
	}
	if want := [4]float64{.75, 0, .25, 1 - .25*127/255}; math.Abs(look.color[0]-want[0]) > .01 || math.Abs(look.color[2]-want[2]) > .01 || math.Abs(look.color[3]-want[3]) > .01 {
		t.Error("the gradient mixes its stops", look.color, want)
	}
	if look.uv != [2]float64{16. / 64, 0} || look.span != [2]float64{8. / 64, 8. / 32} {
		t.Error("the second frame of the flipbook", look.uv, look.span)
	}
	stepTicks(s, 10)
	if got := e.appearance(s, x).uv[0]; got != 8./64 {
		t.Error("the flipbook loops after three frames", got)
	}
}

func TestParticleFacing(t *testing.T) {
	arrow := pngBytes(drawn(16, 16, func(x, y int) color.NRGBA {
		switch {
		case y >= 6 && x >= 7 && x <= 8:
			return opaque(0xffffff)
		case y < 7 && max(x-8, 7-x) <= y:
			return opaque(0xff4040)
		case x < 2 || x > 13 || y > 13:
			return opaque(0x404040)
		}
		return opaque(0x80b0ff)
	}))
	modes := []string{"rotate_xyz", "rotate_y", "lookat_xyz", "lookat_y", "lookat_direction", "direction_x", "direction_y", "direction_z", "emitter_transform_xy", "emitter_transform_xz", "emitter_transform_yz"}
	files := map[string][]byte{"textures/particle/arrow.png": arrow}
	for _, m := range modes {
		files[m] = []byte(strings.Replace(string(effectFile("test:"+m, `"minecraft:emitter_rate_instant":{"num_particles":1},`+forever+`,"minecraft:particle_appearance_billboard":{"size":[0.5,0.5],"facing_camera_mode":"`+m+`",
			"direction":{"mode":"custom","custom_direction":[1,0.5,0]},"uv":{"uv":[0,0],"uv_size":[1,1]}}`)), "particle/dot", "particle/arrow", 1))
	}
	s := effectSession(t, files)
	fillBlocks(t, s, [3]int{-9, 3, -4}, [3]int{9, 3, 4}, "minecraft:stone", nil)
	for i, m := range modes {
		if s.emit("test:"+m, vec{float32(6 - i%6*2), float32(7 - i/6*2), 0}) == nil {
			t.Fatal(m)
		}
	}
	shot, _ := s.renderAtSize(vec{1, 8.5, -6}, vec{1, 6, 0}, 960, 540)
	picture(t, "particles-facing", shot)
	if len(s.problemList) > 0 {
		t.Fatal(s.problemList)
	}
	cam := newCamera(vec{1, 8, -6}, 0, 20, 320, 180, 70)
	axes := func(mode string) (vec, vec, vec) {
		for _, e := range s.active {
			if e.name == "test:"+mode {
				r, u := e.axes(s, e.particles[0], &cam)
				return r, u, r.Cross(u)
			}
		}
		t.Fatal(mode)
		return vec{}, vec{}, vec{}
	}
	heading := vec{1, .5, 0}.Normalize()
	for _, m := range modes {
		r, u, n := axes(m)
		if math.Abs(float64(r.Len()-1)) > 1e-4 || math.Abs(float64(u.Len()-1)) > 1e-4 || math.Abs(float64(r.Dot(u))) > 1e-4 {
			t.Errorf("%s: %v and %v are no frame", m, r, u)
		}
		ok := true
		switch m {
		case "rotate_xyz":
			ok = near(r, cam.right, 1e-5) && near(u, cam.up, 1e-5)
		case "rotate_y", "lookat_y":
			ok = near(u, vec{0, 1, 0}, 1e-5) && n[2] < 0
		case "lookat_xyz":
			ok = n.Dot(cam.eye.Sub(vec{2, 7, 0}).Normalize()) > .9999
		case "lookat_direction", "direction_x":
			ok = near(r, heading, 1e-4)
		case "direction_y":
			ok = near(u, heading, 1e-4) && r[1] > .8
		case "direction_z":
			ok = near(n, heading, 1e-4) || near(n, heading.Mul(-1), 1e-4)
		case "emitter_transform_xy":
			ok = near(r, vec{1, 0, 0}, 1e-5) && near(u, vec{0, 1, 0}, 1e-5)
		case "emitter_transform_xz":
			ok = near(r, vec{1, 0, 0}, 1e-5) && near(u, vec{0, 0, 1}, 1e-5)
		case "emitter_transform_yz":
			ok = near(r, vec{0, 0, 1}, 1e-5) && near(u, vec{0, 1, 0}, 1e-5)
		}
		if !ok {
			t.Errorf("%s: %v %v", m, r, u)
		}
	}
}

func TestParticleEvents(t *testing.T) {
	quick := `"minecraft:emitter_rate_instant":{"num_particles":1},"minecraft:emitter_lifetime_once":{"active_time":1},"minecraft:particle_lifetime_expression":{"max_lifetime":0.5}`
	s := effectSession(t, map[string][]byte{
		"main": effectFile("test:main", quick+`,"minecraft:emitter_lifetime_events":{"creation_event":"start","expiration_event":["done"],"timeline":{"0.25":"middle"}},
			"minecraft:particle_lifetime_events":{"expiration_event":"burst","timeline":{"0.1":"mark"}}`,
			`"events":{"start":{"sequence":[{"sound_effect":{"event_name":"test.start"}},{"expression":"v.started = 1;"}]},
				"middle":{"particle_effect":{"effect":"test:child","type":"emitter","pre_effect_expression":"v.size = 3;"}},
				"mark":{"expression":"v.marked = 5;"},
				"burst":{"particle_effect":{"effect":"test:drop","type":"particle_with_velocity"}},
				"done":{"randomize":[{"weight":0,"particle_effect":{"effect":"test:never","type":"emitter"}},{"weight":1,"particle_effect":{"effect":"test:last","type":"emitter"}}]}}`),
		"child": effectFile("test:child", quick),
		"last":  effectFile("test:last", quick),
		"never": effectFile("test:never", quick),
		"drop":  effectFile("test:drop", `"minecraft:emitter_rate_manual":{"max_particles":5},"minecraft:emitter_lifetime_once":{"active_time":1},"minecraft:particle_lifetime_expression":{"max_lifetime":0.5}`),
		"chain": effectFile("test:chain", quick+`,"minecraft:emitter_lifetime_events":{"creation_event":"again"}`, `"events":{"again":{"particle_effect":{"effect":"test:chain","type":"emitter"}}}`),
		"walk": effectFile("test:walk", `"minecraft:emitter_rate_manual":{"max_particles":5},"minecraft:emitter_lifetime_once":{"active_time":9},"minecraft:emitter_lifetime_events":{"looping_travel_distance_events":[{"distance":1,"effects":["step"]}]}`,
			`"events":{"step":{"expression":"v.steps = (v.steps ?? 0) + 1;"}}`),
	})
	e := s.emit("test:main", vec{0, 5, 0})
	names := func() string {
		var out []string
		for _, e := range s.active {
			out = append(out, strings.TrimPrefix(e.name, "test:"))
		}
		return strings.Join(out, " ")
	}
	stepTicks(s, 1)
	if e.vars["started"].n != 1 {
		t.Error("the creation event ran", e.vars)
	}
	if rows := s.soundsState(); !strings.Contains(fmt.Sprint(rows), "test.start") {
		t.Error("the sound of the event", rows)
	}
	stepTicks(s, 2)
	if e.particles[0].vars["marked"].n != 5 {
		t.Error("the particle's timeline")
	}
	stepTicks(s, 2)
	if got := names(); got != "main child" || s.active[1].vars["size"].n != 3 {
		t.Error("the timeline started the child", got)
	}
	stepTicks(s, 5)
	if got := names(); got != "main child drop" || len(s.active[2].particles) != 1 {
		t.Error("the particle's end made another one", got)
	}
	stepTicks(s, 11)
	if got := names(); !strings.Contains(got, "last") || strings.Contains(got, "never") {
		t.Error("the end chose by weight", got)
	}
	// An effect that starts itself ends at the budget, and says so.
	s.effects.clear()
	s.emit("test:chain", vec{0, 5, 0})
	if len(s.active) > maxEventsPerRun+1 || !strings.Contains(strings.Join(s.problemList, ";"), "more than") {
		t.Error("a chain of effects", len(s.active), s.problemList)
	}
	s.effects.clear()
	walker := spawnActor(s, 3, "minecraft:pig", vec{0, 5, 0}, 0)
	w := s.emitWith("test:walk", vec{0, 5, 0}, func(e *emitter) { e.bound, e.actor = true, 3 })
	for range 20 {
		walker.Position[0] += .2
		stepTicks(s, 1)
	}
	stepTicks(s, 4)
	if n := w.vars["steps"].n; n != 3 && n != 4 {
		t.Error("an event for each block travelled", n)
	}
}

func TestSpawnedEffectsHaveVariablesAndProblems(t *testing.T) {
	files := map[string][]byte{"textures/particle/dot.png": dotTexture,
		"particles/a.json": effectFile("test:tinted", `"minecraft:emitter_rate_instant":{"num_particles":"v.count"},`+forever+`,"minecraft:emitter_local_space":{"position":true},
			"minecraft:particle_appearance_tinting":{"color":["v.color.r","v.color.g","v.color.b",1]}`),
		"particles/b.json": effectFile("test:broken", `"minecraft:emitter_rate_instant":{"num_particles":"math.nope(1)"}`)}
	d, _ := joinedSession(t, map[string][]byte{"textures/particle/dot.png": dotTexture, "particles/a.json": files["particles/a.json"]}, nil)
	pig := spawnActor(d, 7, "minecraft:pig", vec{3, 5, 0}, 0)
	pig.unique = 70
	vars := `[{"name":"variable.count","value":{"type":"float","value":6}},
		{"name":"variable.color","value":{"type":"member_array","value":[{"name":".r","value":{"type":"float","value":1}},{"name":".g","value":{"type":"float","value":0.5}},{"name":".b","value":{"type":"float","value":0}}]}}]`
	d.receive(&packet.SpawnParticleEffect{EntityUniqueID: 70, Position: vec{0, 1, 0}, ParticleName: "test:tinted", MoLangVariables: protocol.Option([]byte(vars))})
	if len(d.active) != 1 || len(d.active[0].particles) != 6 {
		t.Fatal("the variables set the count", d.problemList)
	}
	e := d.active[0]
	if got := e.appearance(d, e.particles[0]).color; got != [4]float64{1, .5, 0, 1} {
		t.Error("the variables set the colour", got)
	}
	pig.Position = vec{5, 5, 0}
	stepTicks(d, 5)
	if !near(e.particles[0].position, vec{5, 6, 0}, 1e-4) {
		t.Error("the effect follows its entity", e.particles[0].position)
	}
	// What a script reads.
	row := d.state()["particles"].(object)["emitters"].([]object)[0]
	if row["effect"] != "test:tinted" || row["count"] != 6 || row["actor"] != uint64(7) {
		t.Error(row)
	}
	if _, err := json.Marshal(row); err != nil {
		t.Error(err)
	}
	a := loadAssets([]layer{{name: "p", files: files}})
	b := startSession(d.data, a, plainSkin)
	b.receive(&packet.SpawnParticleEffect{EntityUniqueID: -1, ParticleName: "test:broken"})
	b.receive(&packet.SpawnParticleEffect{EntityUniqueID: -1, ParticleName: "test:unknown"})
	b.receive(&packet.SpawnParticleEffect{EntityUniqueID: 5, ParticleName: "test:tinted"})
	all := strings.Join(b.allProblems(), "\n")
	for _, want := range []string{"math.nope", "test:broken cannot be read", "test:unknown is in no pack", "no entity 5"} {
		if !strings.Contains(all, want) {
			t.Errorf("no problem says %q:\n%s", want, all)
		}
	}
	if b.particleState()["broken"].(map[string]string)["test:broken"] == "" {
		t.Error("the state names the broken effect")
	}
}

func TestParticleMaterials(t *testing.T) {
	soft := pngBytes(drawn(32, 32, func(x, y int) color.NRGBA {
		r := math.Hypot(float64(x)-15.5, float64(y)-15.5) / 15.5
		return color.NRGBA{255, 160, 60, uint8(255 * max(0, 1-r))}
	}))
	files := map[string][]byte{"textures/particle/dot.png": soft}
	names := []string{"particles_alpha", "particles_blend", "particles_add", "particles_opaque"}
	for _, m := range names {
		files["particles/"+m+".json"] = []byte(strings.Replace(string(effectFile("test:"+m, `"minecraft:emitter_rate_instant":{"num_particles":1},`+forever+
			`,"minecraft:particle_appearance_billboard":{"size":[0.8,0.8],"facing_camera_mode":"rotate_xyz","uv":{"uv":[0,0],"uv_size":[1,1]}}`)), `"particles_alpha"`, `"`+m+`"`, 1))
	}
	s, _ := joinedSession(t, files, nil)
	land(s, 2)
	fillBlocks(t, s, [3]int{-9, 3, -4}, [3]int{9, 9, 4}, "minecraft:blue_concrete", nil)
	for i, m := range names {
		s.emit("test:"+m, vec{float32(3 - i*2), 6, -5})
	}
	im, cam := s.renderAtSize(vec{0, 6, -9}, vec{0, 6, 0}, 960, 540)
	picture(t, "particles-materials", im)
	at := func(i int, r float32) [3]int { return sample(im, vec{float32(3 - i*2), 6 + r, -5}, cam) }
	wall := sample(im, vec{-5, 6, -4}, cam)
	// The documentation: pixels with an alpha of 0 are clear, all others solid.
	if c := at(0, .7); c[0] < 240 {
		t.Error("alpha is solid where the texture is nearly clear", c)
	}
	if c := sample(im, vec{3.7, 6.7, -5}, cam); c != wall {
		t.Error("alpha is clear at the corner", c, wall)
	}
	mid := at(1, .4)
	if mid[0] < 100 || mid[0] > 180 || mid[2] < 60 {
		t.Error("blend mixes with the wall", mid)
	}
	if c := at(2, .1); c[2] < wall[2] || c[0] < 200 {
		t.Error("add keeps the wall's blue", c, wall)
	}
	if c := at(3, .75); c[0] < 240 {
		t.Error("opaque has no clear pixels", c)
	}
}
