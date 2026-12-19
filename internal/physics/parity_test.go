package physics

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// The azalea traces were recorded by the retired Rust build, running each scenario in azalea's own ECS: the
// pathfinder Simulation for a player, PhysicsPlugin and EntityPlugin for a bare entity. They are frozen, so the
// scenarios and clip cases are too; -write-parity-inputs rewrites the inputs the traces were made from.
var writeParityInputs = flag.Bool("write-parity-inputs", false, "write the parity scenarios and clip cases for the azalea oracle")

type snapshot struct {
	P     [3]float64 `json:"p"`
	V     [3]float64 `json:"v"`
	G     bool       `json:"g"`
	LG    bool       `json:"lg"`
	H     bool       `json:"h"`
	VC    bool       `json:"vc"`
	F     float64    `json:"f"`
	W     float64    `json:"w"`
	L     float64    `json:"l"`
	TW    bool       `json:"tw"`
	J     uint32     `json:"j"`
	XA    float32    `json:"xa"`
	ZA    float32    `json:"za"`
	BB    [6]float64 `json:"bb"`
	S     *bool      `json:"s,omitempty"`
	C     *bool      `json:"c,omitempty"`
	Pose  *string    `json:"pose,omitempty"`
	Speed *float64   `json:"speed,omitempty"`
	FF    *bool      `json:"ff,omitempty"`
	OC    *bool      `json:"oc,omitempty"`
}

type trace struct {
	Name  string     `json:"name"`
	Ticks []snapshot `json:"ticks"`
}

var poseNames = []string{
	"Standing", "FallFlying", "Sleeping", "Swimming", "SpinAttack", "Crouching", "LongJumping", "Dying",
	"Croaking", "UsingTongue", "Sitting", "Roaring", "Sniffing", "Emerging", "Digging", "Sliding",
	"Shooting", "Inhaling",
}

var walkNames = map[string]WalkDirection{
	"none": WalkNone, "forward": WalkForward, "backward": WalkBackward, "left": WalkLeft, "right": WalkRight,
	"forward_right": WalkForwardRight, "forward_left": WalkForwardLeft,
	"backward_right": WalkBackwardRight, "backward_left": WalkBackwardLeft,
}

var sprintNames = map[string]SprintDirection{
	"forward": SprintForward, "forward_right": SprintForwardRight, "forward_left": SprintForwardLeft,
}

func vec3Of(v [3]float64) core.Vec3 { return core.Vec3{X: v[0], Y: v[1], Z: v[2]} }

func sceneEnv(name string, chunks [][2]int32, blocks [][4]int64) Env {
	s := world.NewDefaultChunkStorage()
	for _, c := range chunks {
		s.Upsert(core.ChunkPos{X: c[0], Z: c[1]}, world.NewChunk())
	}
	w := world.NewWorldWithChunks(world.NewWorldName(name), s, nil)
	for _, b := range blocks {
		w.SetBlockState(core.BlockPos{X: int32(b[0]), Y: int32(b[1]), Z: int32(b[2])}, block.State(b[3]))
	}
	return Env{World: w}
}

func runScenario(sc scenario) []snapshot {
	start := vec3Of(sc.Start)
	var b *Body
	var env Env
	if sc.Mode == "player" {
		env = sceneEnv("azalea:simulation", sc.Chunks, sc.Blocks)
		b = NewPlayer(start)
	} else {
		env = sceneEnv("minecraft:overworld", sc.Chunks, sc.Blocks)
		b = NewEntity(registry.EntityKind(*sc.Kind), start)
	}
	if sc.Velocity != nil {
		b.Physics.Velocity = vec3Of(*sc.Velocity)
	}
	if sc.Speed != nil {
		b.Attributes.MovementSpeed.Base = *sc.Speed
	}
	if sc.StepHeight != nil {
		b.Attributes.StepHeight.Base = *sc.StepHeight
	}
	if sc.WaterEfficiency != nil {
		b.Attributes.WaterMovementEfficiency.Base = *sc.WaterEfficiency
	}
	if sc.JumpBoost != nil {
		b.Effects[registry.MobEffectJumpBoost] = *sc.JumpBoost
	}
	if sc.Flying != nil && b.Player != nil {
		b.Player.Flying = *sc.Flying
	}
	if sc.FallFlying != nil && b.Player != nil {
		b.Player.FallFlying = *sc.FallFlying
	}
	if sc.Look != nil {
		b.Look = core.LookDirection{YRot: sc.Look[0], XRot: sc.Look[1]}
	}

	out := make([]snapshot, 0, len(sc.Ticks))
	for _, in := range sc.Ticks {
		applyTickInput(b, in)
		Tick(env, b)
		out = append(out, snapshotOf(b))
	}
	return out
}

func applyTickInput(b *Body, in tickInput) {
	if in.Walk != "" {
		b.Walk(walkNames[in.Walk])
	}
	if in.Sprint != "" {
		b.Sprint(sprintNames[in.Sprint])
	}
	if in.Jump != nil {
		b.Jumping = *in.Jump
	}
	if in.Crouch != nil {
		b.SetCrouching(*in.Crouch)
	}
	if in.Look != nil {
		b.Look = core.LookDirection{YRot: in.Look[0], XRot: in.Look[1]}
	}
	if in.KnockbackSet != nil {
		b.ApplyKnockback(SetVelocity{vec3Of(*in.KnockbackSet)})
	}
	if in.KnockbackAdd != nil {
		b.ApplyKnockback(AddVelocity{vec3Of(*in.KnockbackAdd)})
	}
	if in.JumpBoost != nil {
		if in.JumpBoost.Amplifier == nil {
			delete(b.Effects, registry.MobEffectJumpBoost)
		} else {
			b.Effects[registry.MobEffectJumpBoost] = *in.JumpBoost.Amplifier
		}
	}
}

func snapshotOf(b *Body) snapshot {
	p := &b.Physics
	bb := p.BoundingBox
	s := snapshot{
		P: [3]float64{b.Position.X, b.Position.Y, b.Position.Z},
		V: [3]float64{p.Velocity.X, p.Velocity.Y, p.Velocity.Z},
		G: p.OnGround, LG: p.LastOnGround, H: p.HorizontalCollision, VC: p.VerticalCollision,
		F: p.FallDistance, W: p.WaterFluidHeight, L: p.LavaFluidHeight, TW: p.WasTouchingWater,
		J: p.NoJumpDelay, XA: p.XAcceleration, ZA: p.ZAcceleration,
		BB:    [6]float64{bb.Min.X, bb.Min.Y, bb.Min.Z, bb.Max.X, bb.Max.Y, bb.Max.Z},
		Speed: ptr(b.Attributes.MovementSpeed.Calculate()),
		OC:    ptr(b.OnClimbable),
	}
	if pl := b.Player; pl != nil {
		s.S = ptr(pl.Sprinting)
		s.C = ptr(pl.Crouching)
		s.Pose = ptr(poseName(pl.Pose))
		s.FF = ptr(pl.FallFlying)
	} else {
		s.C = ptr(false)
	}
	return s
}

func poseName(p entity.Pose) string {
	if int(p) < len(poseNames) {
		return poseNames[p]
	}
	return fmt.Sprint(int(p))
}

func readGzip(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(gz)
}

func readGzipJSON(t *testing.T, path string, v any) bool {
	t.Helper()
	data, err := readGzip(path)
	if os.IsNotExist(err) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return true
}

// checkParityInput keeps the oracle's input in step with the Go
// definitions: it writes the file under -write-parity-inputs and otherwise
// fails when the file is stale, since the azalea results would then be for
// other inputs.
func checkParityInput(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if *writeParityInputs {
		var buf bytes.Buffer
		gz, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		gz.Write(data)
		gz.Close()
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	old, err := readGzip(path)
	if err != nil {
		t.Fatalf("%v; run with -write-parity-inputs", err)
	}
	if !bytes.Equal(old, data) {
		t.Fatalf("%s is stale: run with -write-parity-inputs and make the azalea results again", path)
	}
}

type differ struct {
	t        *testing.T
	failures int
	maxDiff  float64
	values   int
	exact    int
}

func (d *differ) fail(format string, args ...any) {
	d.t.Helper()
	d.failures++
	if d.failures <= 15 {
		d.t.Errorf(format, args...)
	}
}

func (d *differ) float(where, field string, got, want float64) {
	d.t.Helper()
	d.values++
	if math.Float64bits(got) == math.Float64bits(want) || math.IsNaN(got) && math.IsNaN(want) {
		d.exact++
		return
	}
	d.maxDiff = max(d.maxDiff, math.Abs(got-want))
	d.fail("%s %s = %v, azalea %v", where, field, got, want)
}

func (d *differ) same(where, field string, got, want any) {
	d.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		d.fail("%s %s = %v, azalea %v", where, field, got, want)
	}
}

func optional[T any](p *T) any {
	if p == nil {
		return "absent"
	}
	return *p
}

func (d *differ) snapshot(where string, got, want snapshot) {
	d.t.Helper()
	for i, axis := range []string{"x", "y", "z"} {
		d.float(where, "position "+axis, got.P[i], want.P[i])
		d.float(where, "velocity "+axis, got.V[i], want.V[i])
	}
	for i := range 6 {
		d.float(where, fmt.Sprintf("bounding box %d", i), got.BB[i], want.BB[i])
	}
	d.float(where, "fall distance", got.F, want.F)
	d.float(where, "water height", got.W, want.W)
	d.float(where, "lava height", got.L, want.L)
	d.float(where, "x acceleration", float64(got.XA), float64(want.XA))
	d.float(where, "z acceleration", float64(got.ZA), float64(want.ZA))
	if want.Speed != nil {
		d.float(where, "speed", *got.Speed, *want.Speed)
	}
	d.same(where, "on ground", got.G, want.G)
	d.same(where, "last on ground", got.LG, want.LG)
	d.same(where, "horizontal collision", got.H, want.H)
	d.same(where, "vertical collision", got.VC, want.VC)
	d.same(where, "touching water", got.TW, want.TW)
	d.same(where, "no jump delay", got.J, want.J)
	d.same(where, "sprinting", optional(got.S), optional(want.S))
	d.same(where, "crouching", optional(got.C), optional(want.C))
	d.same(where, "pose", optional(got.Pose), optional(want.Pose))
	d.same(where, "fall flying", optional(got.FF), optional(want.FF))
	d.same(where, "on climbable", optional(got.OC), optional(want.OC))
}

// TestAzaleaParity runs every scenario and compares each tick's position,
// velocity, bounding box and movement state with azalea's.
func TestAzaleaParity(t *testing.T) {
	scenarios := parityScenarios(t)
	checkParityInput(t, "testdata/parity_scenarios.json.gz", map[string]any{"scenarios": scenarios})
	var oracle struct {
		Traces []trace `json:"traces"`
	}
	if !readGzipJSON(t, "testdata/azalea_traces.json.gz", &oracle) {
		t.Skip("no azalea traces yet")
	}
	if len(oracle.Traces) != len(scenarios) {
		t.Fatalf("%d azalea traces for %d scenarios", len(oracle.Traces), len(scenarios))
	}
	d := &differ{t: t}
	ticks := 0
	for i, sc := range scenarios {
		want := oracle.Traces[i]
		if want.Name != sc.Name || len(want.Ticks) != len(sc.Ticks) {
			t.Fatalf("azalea trace %d is %q with %d ticks, want %q with %d", i, want.Name, len(want.Ticks), sc.Name, len(sc.Ticks))
		}
		got := runScenario(sc)
		before := d.failures
		for tick := range got {
			d.snapshot(fmt.Sprintf("%s tick %d:", sc.Name, tick+1), got[tick], want.Ticks[tick])
			if d.failures > before {
				break
			}
		}
		ticks += len(got)
	}
	t.Logf("%d scenarios, %d ticks, %d float values: %d bit-exact, largest difference %g",
		len(scenarios), ticks, d.values, d.exact, d.maxDiff)
	if d.failures > 0 {
		t.Fatalf("%d differences from azalea", d.failures)
	}
}

type clipCase struct {
	Shape string     `json:"shape"`
	Fluid string     `json:"fluid"`
	From  [3]float64 `json:"from"`
	To    [3]float64 `json:"to"`
}

type clipResult struct {
	Location  [3]float64 `json:"location"`
	Direction string     `json:"direction"`
	BlockPos  [3]int32   `json:"block_pos"`
	Inside    bool       `json:"inside"`
	Miss      bool       `json:"miss"`
}

var clipShapes = map[string]BlockShapeType{
	"collider": ShapeCollider, "outline": ShapeOutline, "visual": ShapeVisual,
	"fall_damage_resetting": ShapeFallDamageResetting,
}

var clipFluids = map[string]FluidPickType{
	"none": FluidPickNone, "source_only": FluidPickSourceOnly, "any": FluidPickAny, "water": FluidPickWater,
}

var directionDebugNames = map[core.Direction]string{
	core.Down: "Down", core.Up: "Up", core.North: "North", core.South: "South", core.West: "West", core.East: "East",
}

func clipWorld(t testing.TB) *sceneWorld {
	w := newSceneWorld(t)
	stone := block.Default(registry.BlockKindStone)
	w.fill(-6, 60, -6, 6, 60, 6, stone)
	kinds := [][]string{
		{"stone_slab", "type", "top"}, {"stone_slab", "type", "bottom", "waterlogged", "true"},
		{"oak_stairs", "facing", "east", "half", "top", "shape", "outer_left"}, {"oak_fence", "north", "true", "east", "true"},
		{"cobblestone_wall", "up", "true", "north", "tall"}, {"short_grass"}, {"tall_grass", "half", "lower"},
		{"bamboo", "leaves", "large"}, {"pointed_dripstone"}, {"ladder", "facing", "west"}, {"glass_pane", "east", "true"},
		{"cobweb"}, {"scaffolding"}, {"powder_snow"}, {"kelp"}, {"seagrass"}, {"bubble_column"},
		{"snow", "layers", "3"}, {"white_carpet"}, {"chest", "facing", "south"}, {"lantern", "hanging", "true"},
		{"end_rod", "facing", "up"}, {"small_dripleaf", "half", "upper"}, {"hanging_roots"}, {"vine", "north", "true"},
		{"sweet_berry_bush"}, {"oak_leaves"}, {"hopper"}, {"brewing_stand"}, {"lectern"},
	}
	i := 0
	for x := int32(-5); x <= 5; x += 2 {
		for z := int32(-5); z <= 5; z += 2 {
			if i >= len(kinds) {
				break
			}
			k := kinds[i]
			kind, ok := registry.BlockKindByName(k[0])
			if !ok {
				t.Fatalf("no block %s", k[0])
			}
			w.set(x, 61, z, w.state(kind, k[1:]...))
			i++
		}
	}
	for z := int32(-5); z <= 5; z++ {
		w.set(6, 61, z, waterState(t, max(int(8-(z+5)), 0)))
		w.set(-6, 61, z, lavaState(t, max(int(8-(z+5)/2), 1)))
	}
	falling, _ := block.Default(registry.BlockKindWater).WithInt(levelProperty(registry.BlockKindWater), 9)
	w.fill(6, 62, -5, 6, 63, -3, falling)
	return w
}

func levelProperty(kind registry.BlockKind) block.Property {
	p, _ := block.PropertyOf(kind, "level")
	return p
}

func lavaState(t testing.TB, amount int) block.State {
	t.Helper()
	s, ok := block.Default(registry.BlockKindLava).WithInt(levelProperty(registry.BlockKindLava), max(8-amount, 0))
	if !ok {
		t.Fatalf("no lava with amount %d", amount)
	}
	return s
}

func clipCases() []clipCase {
	seed := uint64(0x9e3779b97f4a7c15)
	next := func(lo, hi int) float64 {
		seed = seed*6364136223846793005 + 1442695040888963407
		span := uint64(hi - lo)
		return float64(int64(seed>>33%span)+int64(lo)) / 1000
	}
	var rays [][2][3]float64
	for range 80 {
		from := [3]float64{next(-7000, 7000), next(60500, 66000), next(-7000, 7000)}
		to := [3]float64{next(-7000, 7000), next(59000, 63000), next(-7000, 7000)}
		rays = append(rays, [2][3]float64{from, to})
	}
	for x := -5.5; x <= 6.5; x += 2 {
		rays = append(rays, [2][3]float64{{x + 0.25, 64.5, -6.3}, {x + 0.2, 61.2, 6.4}})
		rays = append(rays, [2][3]float64{{x, 61.3, -7}, {x, 61.3, 7}})
	}
	rays = append(rays, [2][3]float64{{-5.5, 61.2, -5.5}, {-5.5, 61.2, -5.5}})
	rays = append(rays, [2][3]float64{{6.5, 61.9, 0.5}, {6.5, 60.5, 0.5}})
	var out []clipCase
	for _, shape := range []string{"collider", "outline", "visual", "fall_damage_resetting"} {
		for _, fluid := range []string{"none", "source_only", "any", "water"} {
			for _, r := range rays {
				out = append(out, clipCase{Shape: shape, Fluid: fluid, From: r[0], To: r[1]})
			}
		}
	}
	return out
}

// TestAzaleaClipParity casts rays of every shape and fluid kind through a
// world of awkward blocks and compares the hits with azalea's.
func TestAzaleaClipParity(t *testing.T) {
	scene := clipWorld(t)
	cases := clipCases()
	checkParityInput(t, "testdata/parity_clips.json.gz", map[string]any{
		"chunks": sceneChunks(), "blocks": scene.list(), "clips": cases,
	})
	var oracle struct {
		Results []clipResult `json:"results"`
	}
	if !readGzipJSON(t, "testdata/azalea_clips.json.gz", &oracle) {
		t.Skip("no azalea clip results yet")
	}
	if len(oracle.Results) != len(cases) {
		t.Fatalf("%d azalea results for %d cases", len(oracle.Results), len(cases))
	}
	env := sceneEnv("minecraft:overworld", sceneChunks(), scene.list())
	d := &differ{t: t}
	hits := 0
	for i, c := range cases {
		hit := Clip(env.World, ClipContext{
			From: vec3Of(c.From), To: vec3Of(c.To), BlockShape: clipShapes[c.Shape], FluidPick: clipFluids[c.Fluid],
		})
		want := oracle.Results[i]
		where := fmt.Sprintf("clip %d (%s, %s, %v to %v):", i, c.Shape, c.Fluid, c.From, c.To)
		for k, axis := range []string{"x", "y", "z"} {
			d.float(where, "location "+axis, [3]float64{hit.Location.X, hit.Location.Y, hit.Location.Z}[k], want.Location[k])
		}
		d.same(where, "direction", directionDebugNames[hit.Direction], want.Direction)
		d.same(where, "block", [3]int32{hit.BlockPos.X, hit.BlockPos.Y, hit.BlockPos.Z}, want.BlockPos)
		d.same(where, "inside", hit.Inside, want.Inside)
		d.same(where, "miss", hit.Miss, want.Miss)
		if !want.Miss {
			hits++
		}
	}
	t.Logf("%d rays, %d hits, %d coordinates: %d bit-exact, largest difference %g", len(cases), hits, d.values, d.exact, d.maxDiff)
	if d.failures > 0 {
		t.Fatalf("%d differences from azalea", d.failures)
	}
}
