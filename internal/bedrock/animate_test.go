package bedrock

import (
	"bytes"
	"image"
	"math"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func bonePose(t *testing.T, a *actor, bone string) boneTransform {
	t.Helper()
	r := a.animator.pose[0]
	i, ok := r.geometry.index[bone]
	if !ok {
		t.Fatalf("no bone %s", bone)
	}
	return r.pose[i]
}

func state(a *actor, alias string) controllerInfo { return a.Model.Controllers[alias] }

func TestProbeControllerTransitionsBlendAndKeyframes(t *testing.T) {
	s := fixtureSession(t, "probe")
	a := spawnActor(s, 7, "azaleajs:probe", vec{.5, 0, .5}, 180)
	other := spawnActor(s, 9, "azaleajs:probe", vec{3.5, 0, .5}, 180)
	stepTicks(s, 10)
	if c := state(a, "motion"); c.State != "idle" || c.Entered != 0 {
		t.Fatal(c)
	}
	// Growth: the interaction sets variant 2 on the server.
	a.Variant = 2
	stepTicks(s, 1)
	if c := state(a, "motion"); c.State != "raise" || c.Blending != "idle" || c.Entered != 1 {
		t.Fatal("tick 11", c)
	}
	weights := 0.0
	for _, an := range a.Model.Animations {
		weights += an.Weight
	}
	if math.Abs(weights-1) > 1e-9 || len(a.Model.Animations) != 2 {
		t.Fatal("blend weights", a.Model.Animations)
	}
	stepTicks(s, 4)
	// Raise has run 0.2 s: linear keyframe 0 -> -125 at 0.45 s.
	// Still blending in: 0.25 of 0.35 s.
	if z := bonePose(t, a, "leftarm").rotation[2]; math.Abs(z-(-125*.2/.45*.25/.35)) > 1e-6 {
		t.Fatal("interpolated keyframe", z)
	}
	stepTicks(s, 2)
	if c := state(a, "motion"); c.Blending != "" {
		t.Fatal("blend should end after 0.35 s", c)
	}
	stepTicks(s, 3)
	if z := bonePose(t, a, "leftarm").rotation[2]; math.Abs(z+125) > 1e-6 {
		t.Fatal("keyframe at 0.45 s", z)
	}
	stepTicks(s, 40)
	if z := bonePose(t, a, "leftarm").rotation[2]; math.Abs(z+125) > 1e-6 {
		t.Fatal("loop after 2 s", z)
	}
	scale := bonePose(t, a, "chassis").scale[1]
	if math.Abs(scale-(1.12-.12*math.Cos(math.Pi*.45))) > 1e-6 {
		t.Fatal("MoLang scale channel", scale)
	}
	if c := state(other, "motion"); c.State != "idle" || c.Entered != 0 {
		t.Fatal("second actor left idle", c)
	}
	// Recovery: the server returns the variant to 0.
	a.Variant = 0
	stepTicks(s, 1)
	if c := state(a, "motion"); c.State != "idle" || c.Entered != 2 || c.Blending != "raise" {
		t.Fatal("recovery", c)
	}
	// Respawning creates a new actor whose controller starts over.
	delete(s.actors, 7)
	stepTicks(s, 1)
	again := spawnActor(s, 11, "azaleajs:probe", vec{.5, 0, .5}, 180)
	again.Variant = 2
	again.unique = 12
	stepTicks(s, 1)
	if c := state(again, "motion"); c.State != "raise" || c.Entered != 1 || c.Time != .05 {
		t.Fatal("respawn did not reset", c)
	}
}

func TestLanternPropertyControllerEntryExitAndFinish(t *testing.T) {
	s := fixtureSession(t, "lantern")
	a := spawnActor(s, 5, "labtest:lantern", vec{.5, 0, .5}, 180)
	other := spawnActor(s, 6, "labtest:lantern", vec{3.5, 0, .5}, 180)
	for _, x := range []*actor{a, other} {
		x.Properties = map[string]any{"labtest:phase": 0.0}
	}
	stepTicks(s, 5)
	if c := state(a, "phases"); c.State != "rest" || a.Model.Variables["sway_weight"] != .5 {
		t.Fatal(c, a.Model.Variables)
	}
	quads := a.Model.Quads
	a.Properties = map[string]any{"labtest:phase": 1.0}
	stepTicks(s, 1)
	if c := state(a, "phases"); c.State != "growing" || a.Model.Variables["grow_count"] != 1.0 || a.Model.Variables["sway_weight"] != 0.0 {
		t.Fatal("on_entry", c, a.Model.Variables)
	}
	if a.Model.Textures[0] != "textures/entity/lantern_glow" {
		t.Fatal("render controller texture", a.Model.Textures)
	}
	stepTicks(s, 30)
	if sc := bonePose(t, a, "lamp").scale; math.Abs(sc[0]-1.5) > 1e-9 {
		t.Fatal("hold_on_last_frame", sc)
	}
	// The glow texture ships as TGA; grow fires each event once although it
	// holds its last frame.
	if im, err := s.assets.texture("textures/entity/lantern_glow"); err != nil || im.Rect.Dx() == 0 {
		t.Fatal("TGA texture", err)
	}
	if got := eventNames(a.Model.Events); !reflect.DeepEqual(got, []string{"timeline:", "sound:labtest.lantern.chime", "particle:labtest:lantern_spark"}) ||
		a.Model.Variables["grow_events"] != 1.0 || len(other.Model.Events) != 0 {
		t.Fatal("grow events", got, a.Model.Variables)
	}
	if e := a.Model.Events[1]; e.File != "sounds/labtest/lantern_chime" || !e.Present || !e.Played || s.audio.played != 1 {
		t.Fatal("chime from the pack's sound_definitions.json", e, s.audio.state())
	}
	if wick, lamp := a.Model.Landmarks["wick"], a.Model.Landmarks["lamp"]; wick[1] <= lamp[1] {
		t.Fatal("wick locator", wick, lamp)
	}
	a.Properties = map[string]any{"labtest:phase": 2.0}
	stepTicks(s, 1)
	if c := state(a, "phases"); c.State != "recovering" || a.Model.Variables["sway_weight"] != .5 {
		t.Fatal("on_exit", c, a.Model.Variables)
	}
	stepTicks(s, 30)
	if c := state(a, "phases"); c.State != "recovering" {
		t.Fatal("left before the animation finished", c)
	}
	stepTicks(s, 1)
	if c := state(a, "phases"); c.State != "rest" || c.Entered != 3 {
		t.Fatal("all_animations_finished", c)
	}
	stepTicks(s, 20)
	if c := state(a, "phases"); c.State != "rest" {
		t.Fatal("property 2 must not re-enter recovery from rest", c)
	}
	if c := state(other, "phases"); c.State != "rest" || c.Entered != 0 || other.Model.Variables["grow_count"] != 0.0 {
		t.Fatal("second actor changed", c, other.Model.Variables)
	}
	// Part visibility hides the fins after the third growth.
	for range 2 {
		a.Properties = map[string]any{"labtest:phase": 1.0}
		stepTicks(s, 2)
		a.Properties = map[string]any{"labtest:phase": 2.0}
		stepTicks(s, 40)
	}
	if a.Model.Variables["grow_count"] != 3.0 || a.Model.Quads != quads-12 {
		t.Fatal("part visibility", a.Model.Variables, a.Model.Quads, quads)
	}
}

func actorPixels(im *image.RGBA, shot actorShot) []byte {
	if shot.Bounds == nil {
		return nil
	}
	var out []byte
	b := shot.Bounds
	for y := b[1]; y <= b[3]; y++ {
		out = append(out, im.Pix[4*(y*im.Rect.Dx()+b[0]):4*(y*im.Rect.Dx()+b[2]+1)]...)
	}
	return out
}

func TestVisibleMotionAtFixedTicks(t *testing.T) {
	for _, v := range variants {
		t.Run(v.kind, func(t *testing.T) {
			s := fixtureSession(t, v.packs...)
			addFloor(s, "white_concrete", -1)
			a := spawnActor(s, 1, v.kind, vec{.5, 0, .5}, 180)
			v.rest(a)
			s.freeCamera = lookAt(vec{.5, 1.4, -2.8}, vec{.5, .9, .5})
			stepTicks(s, 20)
			v.grow(a)
			stepTicks(s, 1)
			if c := state(a, v.stateAlias); c.State != v.growth {
				t.Fatal(c)
			}
			first, shots := s.renderFrame(320, 180, defaults)
			before := actorPixels(first, shotOf(shots, 1))
			stepTicks(s, 6)
			second, shots := s.renderFrame(320, 180, defaults)
			after := actorPixels(second, shotOf(shots, 1))
			if bytes.Equal(before, after) {
				t.Fatal("no visible motion during growth")
			}
			v.recover(a)
			stepTicks(s, 1)
			if c := state(a, v.stateAlias); c.State != v.recovery {
				t.Fatal("recovery", c)
			}
		})
	}
}

// A movie trace replayed with the same packs renders the same pixels as the
// live session at every logged tick, including animation state.
func TestMovieReplayParity(t *testing.T) {
	live := fixtureSession(t, "probe", "lantern")
	addFloor(live, "white_concrete", -1)
	path := filepath.Join(t.TempDir(), "stage.gob.gz")
	m, err := startMovie(path, live)
	if err != nil {
		t.Fatal(err)
	}
	live.tracer = m
	p := spawnActor(live, 1, "azaleajs:probe", vec{.5, 0, .5}, 180)
	l := spawnActor(live, 2, "labtest:lantern", vec{2.5, 0, .5}, 180)
	l.Properties = map[string]any{"labtest:phase": 0.0}
	live.freeCamera = lookAt(vec{1.5, 1.6, -3}, vec{1.5, .8, .5})
	var frames [][]byte
	for tick := range 90 {
		switch tick {
		case 10:
			p.Variant = 2
			l.Properties = map[string]any{"labtest:phase": 1.0}
		case 30:
			p.Position = p.Position.Add(vec{-.4, 0, 0})
			live.update(protocol.BlockPos{0, 0, -1}, 1000+uint32(len(live.names)-1))
		case 50:
			live.setTime(13000)
			live.sky.rain = .5
			delete(live.actors, 1)
			l.Properties = map[string]any{"labtest:phase": 2.0}
		case 60:
			p = spawnActor(live, 3, "azaleajs:probe", vec{0, 0, .5}, 90)
		}
		live.tick++
		live.stepEffects()
		live.animateActors()
		live.tracer.record(live)
		frames = append(frames, live.render(160, 90, defaults).Pix)
	}
	if _, err := m.stop(live); err != nil {
		t.Fatal(err)
	}
	logged, err := readMovie(path)
	if err != nil || len(logged) != len(frames) {
		t.Fatal(err, len(logged))
	}
	layers, _ := layersFromDirs([]string{filepath.Join("..", "..", "bedrock", "fixtures", "probe"), filepath.Join("..", "..", "bedrock", "fixtures", "lantern")})
	replay := newReplaySession(layers)
	for i, f := range logged {
		replay.applyFrame(f)
		if !bytes.Equal(replay.render(160, 90, defaults).Pix, frames[i]) {
			t.Fatalf("replay differs at tick %d", f.Tick)
		}
	}
}

func TestTemporariesLiveThroughAListOfExpressions(t *testing.T) {
	files := map[string][]byte{
		"entity/layers.json": []byte(`{"format_version":"1.10.0","minecraft:client_entity":{"description":{"identifier":"test:layers","materials":{"default":"entity"},
			"textures":{"default":"textures/entity/layers"},"geometry":{"default":"geometry.test.layers"},"render_controllers":["controller.render.test.layers"],
			"animations":{"turn":"animation.test.turn","beat":"animation.test.beat","main":"controller.animation.test.layers"},
			"scripts":{"animate":["main","beat"],
				"initialize":["t.seed = 7;","v.seed = t.seed;"],
				"pre_animation":["v.list_before = t.seed ?? -1;","v.frame_before = t.said ?? -1;","t.said = q.property('test:layer');","t.start = math.mod(t.said, 256);","v.a = math.mod(t.start, 128);"]}}}}`),
		"textures/entity/layers.png":     grain(0xff8040, 10),
		"models/entity/layers.geo.json":  []byte(`{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.test.layers","texture_width":16,"texture_height":16},"bones":[{"name":"body","pivot":[0,0,0],"cubes":[{"origin":[-1,0,-1],"size":[2,16,2],"uv":[0,0]}]}]}]}`),
		"render_controllers/layers.json": []byte(`{"format_version":"1.8.0","render_controllers":{"controller.render.test.layers":{"geometry":"Geometry.default","materials":[{"*":"Material.default"}],"textures":["Texture.default"]}}}`),
		"animations/layers.json": []byte(`{"format_version":"1.8.0","animations":{
			"animation.test.turn":{"loop":true,"bones":{"body":{"rotation":[0,0,"v.a * 10"]}}},
			"animation.test.beat":{"loop":true,"animation_length":5.0,"timeline":{"0.0":["t.beat = 6;","v.beat = t.beat;"]}}}}`),
		"animation_controllers/layers.json": []byte(`{"format_version":"1.10.0","animation_controllers":{"controller.animation.test.layers":{"initial_state":"rest","states":{
			"rest":{"on_entry":["t.in = 3;","v.rest = t.in;"],"on_exit":["t.out = 4;","v.out = t.out;"],"transitions":[{"turning":"v.a == 3"}]},
			"turning":{"animations":["turn"],"on_entry":["v.exit_before = t.out ?? -1;","t.in = 5;","v.turning = t.in;"]}}}}}`),
	}
	s, _ := joinedSession(t, files, nil)
	receive(t, s, &packet.SyncActorProperty{PropertyData: map[string]any{"type": "test:layers", "properties": []any{map[string]any{"name": "test:layer", "type": int32(0)}}}},
		&packet.AddActor{EntityUniqueID: 5, EntityRuntimeID: 5, EntityType: "test:layers", Position: vec{0, 4, 0},
			EntityProperties: protocol.EntityProperties{IntegerProperties: []protocol.IntegerEntityProperty{{Index: 0, Value: 16752771}}}})
	a := s.actors[5]
	stepTicks(s, 1)
	check := func(want map[string]float64) {
		t.Helper()
		for name, n := range want {
			if got := a.animator.vars[name].n; got != n {
				t.Errorf("tick %d: v.%s = %v, want %v", s.tick, name, got, n)
			}
		}
	}
	want := map[string]float64{"seed": 7, "list_before": -1, "frame_before": -1, "a": 3, "rest": 3, "out": 4, "exit_before": -1, "turning": 5, "beat": 6}
	check(want)
	stepTicks(s, 3)
	check(want)
	if r := bonePose(t, a, "body").rotation[2]; math.Abs(r) != 30 {
		t.Error("the animation that waits for v.a turns the body by", r)
	}
	if problems := a.animator.info().Problems; len(problems) > 0 {
		t.Error(problems)
	}
}
