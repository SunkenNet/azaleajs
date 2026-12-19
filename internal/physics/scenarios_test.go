package physics

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

// The parity scenarios: worlds, setups and inputs that azalea and this
// package both run, tick by tick. Changing them needs the azalea traces to
// be made again; see TestAzaleaParity.

type scenario struct {
	Name            string      `json:"name"`
	Mode            string      `json:"mode"`
	Kind            *uint32     `json:"kind,omitempty"`
	Start           [3]float64  `json:"start"`
	Chunks          [][2]int32  `json:"chunks"`
	Blocks          [][4]int64  `json:"blocks"`
	Velocity        *[3]float64 `json:"velocity,omitempty"`
	Speed           *float64    `json:"speed,omitempty"`
	StepHeight      *float64    `json:"step_height,omitempty"`
	WaterEfficiency *float64    `json:"water_efficiency,omitempty"`
	JumpBoost       *int32      `json:"jump_boost,omitempty"`
	Flying          *bool       `json:"flying,omitempty"`
	FallFlying      *bool       `json:"fall_flying,omitempty"`
	Look            *[2]float32 `json:"look,omitempty"`
	SingleThreaded  bool        `json:"single_threaded,omitempty"`
	Ticks           []tickInput `json:"ticks"`
}

type tickInput struct {
	Walk         string        `json:"walk,omitempty"`
	Sprint       string        `json:"sprint,omitempty"`
	Jump         *bool         `json:"jump,omitempty"`
	Crouch       *bool         `json:"crouch,omitempty"`
	Look         *[2]float32   `json:"look,omitempty"`
	KnockbackSet *[3]float64   `json:"knockback_set,omitempty"`
	KnockbackAdd *[3]float64   `json:"knockback_add,omitempty"`
	JumpBoost    *effectChange `json:"jump_boost,omitempty"`
}

// effectChange is a new amplifier, or nil to remove the effect.
type effectChange struct{ Amplifier *int32 }

func (e effectChange) MarshalJSON() ([]byte, error) {
	if e.Amplifier == nil {
		return []byte("null"), nil
	}
	return []byte(strconv.Itoa(int(*e.Amplifier))), nil
}

func ptr[T any](v T) *T { return &v }

type sceneWorld struct {
	t      testing.TB
	blocks map[core.BlockPos]block.State
}

func newSceneWorld(t testing.TB) *sceneWorld {
	return &sceneWorld{t: t, blocks: map[core.BlockPos]block.State{}}
}

func (w *sceneWorld) fill(x0, y0, z0, x1, y1, z1 int32, s block.State) *sceneWorld {
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			for z := z0; z <= z1; z++ {
				w.blocks[core.BlockPos{X: x, Y: y, Z: z}] = s
			}
		}
	}
	return w
}

func (w *sceneWorld) set(x, y, z int32, s block.State) *sceneWorld {
	return w.fill(x, y, z, x, y, z, s)
}

func (w *sceneWorld) floor(y int32, s block.State) *sceneWorld {
	return w.fill(-12, y, -12, 12, y, 12, s)
}

func (w *sceneWorld) state(kind registry.BlockKind, props ...string) block.State {
	values := map[string]string{}
	for i := 0; i+1 < len(props); i += 2 {
		values[props[i]] = props[i+1]
	}
	return mustState(w.t, kind, values)
}

func (w *sceneWorld) list() [][4]int64 {
	positions := slices.SortedFunc(maps.Keys(w.blocks), func(a, b core.BlockPos) int {
		return cmp.Or(cmp.Compare(a.X, b.X), cmp.Compare(a.Y, b.Y), cmp.Compare(a.Z, b.Z))
	})
	out := make([][4]int64, len(positions))
	for i, p := range positions {
		out[i] = [4]int64{int64(p.X), int64(p.Y), int64(p.Z), int64(w.blocks[p])}
	}
	return out
}

func sceneChunks() [][2]int32 {
	var out [][2]int32
	for x := int32(-2); x <= 1; x++ {
		for z := int32(-2); z <= 1; z++ {
			out = append(out, [2]int32{x, z})
		}
	}
	return out
}

func repeat(n int, in tickInput) []tickInput {
	out := make([]tickInput, n)
	for i := range out {
		out[i] = in
	}
	if n > 0 {
		return out
	}
	return nil
}

func seq(parts ...[]tickInput) []tickInput { return slices.Concat(parts...) }

func walk(dir string) tickInput                       { return tickInput{Walk: dir} }
func sprint(dir string) tickInput                     { return tickInput{Sprint: dir} }
func with(in tickInput, f func(*tickInput)) tickInput { f(&in); return in }

var (
	yes = ptr(true)
	no  = ptr(false)
)

func jumping(in tickInput) tickInput    { in.Jump = yes; return in }
func notJumping(in tickInput) tickInput { in.Jump = no; return in }
func crouching(in tickInput) tickInput  { in.Crouch = yes; return in }
func standing(in tickInput) tickInput   { in.Crouch = no; return in }
func looking(in tickInput, yRot, xRot float32) tickInput {
	in.Look = &[2]float32{yRot, xRot}
	return in
}

func player(name string, w *sceneWorld, start [3]float64, ticks []tickInput) scenario {
	return scenario{Name: name, Mode: "player", Start: start, Chunks: sceneChunks(), Blocks: w.list(), Ticks: ticks}
}

func parityScenarios(t testing.TB) []scenario {
	stone := block.Default(registry.BlockKindStone)
	ground := func() *sceneWorld { return newSceneWorld(t).floor(63, stone) }
	onFloor := [3]float64{0.5, 64, 0.5}
	var out []scenario

	out = append(out, player("walk_forward", ground(), onFloor, seq(repeat(40, walk("forward")), repeat(20, walk("none")))))

	turning := make([]tickInput, 60)
	for i := range turning {
		// The conversion rounds the product, so arm64 cannot fuse it into the subtraction and change the stored inputs.
		turning[i] = looking(tickInput{}, float32(float32(i)*7.3)-40, 10)
	}
	turning[0].Walk = "forward"
	out = append(out, player("walk_turning", ground(), onFloor, turning))

	sj := player("sprint_jump", ground(), onFloor, seq(
		[]tickInput{jumping(sprint("forward"))},
		repeat(79, tickInput{}),
		[]tickInput{notJumping(walk("none"))},
		repeat(20, tickInput{}),
	))
	sj.Look = &[2]float32{30, 0}
	out = append(out, sj)
	sjSingle := sj
	sjSingle.Name = "sprint_jump_single_threaded"
	sjSingle.SingleThreaded = true
	out = append(out, sjSingle)

	strafe := player("strafe", ground(), onFloor, seq(
		repeat(30, walk("forward_left")), repeat(30, walk("backward_right")),
		repeat(20, walk("left")), repeat(20, walk("right")), repeat(10, walk("backward")),
	))
	strafe.Look = &[2]float32{-45, 0}
	out = append(out, strafe)

	platform := func() *sceneWorld {
		return newSceneWorld(t).fill(-1, 63, -1, 1, 63, 1, stone).floor(55, stone)
	}
	out = append(out, player("sneak_edge", platform(), onFloor, seq(
		[]tickInput{crouching(walk("forward"))}, repeat(59, tickInput{}),
		[]tickInput{walk("forward_right")}, repeat(30, tickInput{}),
		[]tickInput{standing(walk("forward"))}, repeat(30, tickInput{}),
	)))

	stepHeight := player("sneak_edge_step_height", newSceneWorld(t).fill(-1, 63, -1, 1, 63, 1, stone).floor(62, stone), onFloor, seq(
		[]tickInput{crouching(walk("forward"))}, repeat(40, tickInput{}),
		[]tickInput{standing(walk("forward"))}, repeat(20, tickInput{}),
	))
	stepHeight.StepHeight = ptr(1.0)
	out = append(out, stepHeight)

	steps := ground()
	steps.fill(-2, 64, 3, 2, 64, 3, steps.state(registry.BlockKindStoneSlab, "type", "bottom"))
	steps.fill(-2, 64, 5, 2, 64, 5, steps.state(registry.BlockKindOakStairs, "facing", "south", "half", "bottom"))
	steps.fill(-2, 64, 6, 2, 64, 6, stone)
	steps.fill(-2, 65, 7, 2, 65, 7, steps.state(registry.BlockKindStoneSlab, "type", "bottom"))
	steps.fill(-2, 64, 7, 2, 64, 7, stone)
	steps.fill(-2, 66, 9, 2, 67, 9, stone)
	out = append(out, player("step_up", steps, onFloor, seq(repeat(60, sprint("forward")), repeat(20, jumping(walk("forward"))))))

	ice := newSceneWorld(t).floor(63, stone)
	ice.fill(-3, 63, 0, 3, 63, 8, block.Default(registry.BlockKindIce))
	ice.fill(-3, 63, 9, 3, 63, 11, block.Default(registry.BlockKindBlueIce))
	ice.fill(-3, 63, -6, 3, 63, -1, block.Default(registry.BlockKindPackedIce))
	out = append(out, player("ice", ice, onFloor, seq(
		repeat(30, sprint("forward")), repeat(30, walk("none")),
		[]tickInput{looking(walk("forward"), 180, 0)}, repeat(40, tickInput{}), repeat(30, walk("none")),
	)))

	slime := newSceneWorld(t).floor(63, block.Default(registry.BlockKindSlimeBlock))
	out = append(out, player("slime_fall", slime, [3]float64{0.5, 72, 0.5}, seq(
		repeat(40, tickInput{}), []tickInput{jumping(walk("forward"))}, repeat(30, tickInput{}),
	)))

	sticky := ground()
	sticky.fill(-3, 63, 1, 3, 63, 4, block.Default(registry.BlockKindHoneyBlock))
	sticky.fill(-3, 63, 5, 3, 63, 9, block.Default(registry.BlockKindSoulSand))
	out = append(out, player("honey_soul_sand", sticky, onFloor, seq(
		[]tickInput{jumping(walk("forward"))}, repeat(80, tickInput{}),
	)))

	ladder := ground()
	ladder.fill(-1, 64, 3, 1, 72, 3, stone)
	ladder.fill(0, 64, 2, 0, 70, 2, ladder.state(registry.BlockKindLadder, "facing", "north"))
	ladder.set(0, 71, 2, ladder.state(registry.BlockKindOakTrapdoor, "facing", "north", "open", "true"))
	out = append(out, player("ladder", ladder, onFloor, seq(
		[]tickInput{jumping(walk("forward"))}, repeat(70, tickInput{}),
		[]tickInput{notJumping(crouching(walk("none")))}, repeat(20, tickInput{}),
		[]tickInput{standing(tickInput{})}, repeat(30, tickInput{}),
		[]tickInput{walk("forward")}, repeat(15, tickInput{}),
	)))

	vines := ground()
	vines.fill(-1, 64, 3, 1, 70, 3, stone)
	vines.fill(0, 64, 2, 0, 69, 2, vines.state(registry.BlockKindVine, "south", "true"))
	vines.fill(-1, 64, -3, -1, 68, -3, block.Default(registry.BlockKindScaffolding))
	out = append(out, player("vines_scaffolding", vines, onFloor, seq(
		[]tickInput{walk("forward")}, repeat(40, tickInput{}),
		[]tickInput{walk("none")}, repeat(20, tickInput{}),
		[]tickInput{looking(walk("forward"), 160, 0)}, repeat(30, tickInput{}),
		[]tickInput{jumping(tickInput{})}, repeat(40, tickInput{}),
		[]tickInput{notJumping(crouching(walk("none")))}, repeat(30, tickInput{}),
	)))

	pool := func(fluid block.State) *sceneWorld {
		w := newSceneWorld(t).floor(58, stone)
		w.fill(-6, 59, -6, 6, 63, 6, stone)
		w.fill(-5, 59, -5, 5, 63, 5, fluid)
		return w
	}
	water := block.Default(registry.BlockKindWater)
	swim := player("water_swim", pool(water), [3]float64{0.5, 66, 0.5}, seq(
		repeat(30, tickInput{}),
		[]tickInput{jumping(tickInput{})}, repeat(30, tickInput{}),
		[]tickInput{notJumping(walk("forward"))}, repeat(20, tickInput{}),
		[]tickInput{sprint("forward")}, repeat(20, tickInput{}),
		[]tickInput{crouching(walk("left"))}, repeat(20, tickInput{}),
		[]tickInput{standing(jumping(walk("backward")))}, repeat(40, tickInput{}),
	))
	out = append(out, swim)
	swimSingle := swim
	swimSingle.Name = "water_swim_single_threaded"
	swimSingle.SingleThreaded = true
	out = append(out, swimSingle)

	efficient := swim
	efficient.Name = "water_swim_efficiency"
	efficient.WaterEfficiency = ptr(0.5)
	out = append(out, efficient)

	flow := newSceneWorld(t).floor(62, stone)
	flow.fill(-1, 63, -1, 1, 63, 10, stone)
	for z := int32(0); z <= 8; z++ {
		flow.set(0, 63, z, waterState(t, 8-int(z)))
	}
	flow.set(0, 64, 0, water)
	out = append(out, player("water_flow", flow, [3]float64{0.5, 63.2, 0.5}, repeat(100, tickInput{})))

	lava := player("lava", pool(block.Default(registry.BlockKindLava)), [3]float64{0.5, 66, 0.5}, seq(
		repeat(30, tickInput{}),
		[]tickInput{jumping(walk("forward"))}, repeat(50, tickInput{}),
	))
	out = append(out, lava)

	bubbles := func(drag string, base registry.BlockKind) *sceneWorld {
		w := newSceneWorld(t).floor(50, stone)
		w.fill(-2, 51, -2, 2, 66, 2, stone)
		w.fill(-1, 51, -1, 1, 66, 1, water)
		w.set(0, 51, 0, block.Default(base))
		w.fill(0, 52, 0, 0, 64, 0, w.state(registry.BlockKindBubbleColumn, "drag", drag))
		return w
	}
	out = append(out, player("bubble_column_up", bubbles("false", registry.BlockKindSoulSand), [3]float64{0.5, 60, 0.5}, repeat(90, tickInput{})))
	out = append(out, player("bubble_column_down", bubbles("true", registry.BlockKindMagmaBlock), [3]float64{0.5, 66.5, 0.5}, seq(
		repeat(40, tickInput{}), []tickInput{jumping(tickInput{})}, repeat(40, tickInput{}),
	)))

	snow := ground()
	snow.fill(-3, 63, 2, 3, 63, 6, block.Default(registry.BlockKindPowderSnow))
	snow.fill(-3, 64, 8, 3, 64, 9, snow.state(registry.BlockKindSnow, "layers", "4"))
	snow.fill(-3, 64, 10, 3, 64, 10, snow.state(registry.BlockKindWhiteCarpet))
	out = append(out, player("powder_snow", snow, onFloor, seq(
		[]tickInput{walk("forward")}, repeat(50, tickInput{}),
		[]tickInput{crouching(tickInput{})}, repeat(20, tickInput{}),
		[]tickInput{standing(jumping(tickInput{}))}, repeat(30, tickInput{}),
	)))

	kb := ground()
	kb.fill(-12, 64, 8, 12, 66, 8, stone)
	out = append(out, player("knockback", kb, onFloor, seq(
		repeat(5, walk("forward")),
		[]tickInput{with(tickInput{}, func(in *tickInput) { in.KnockbackSet = &[3]float64{0.4, 0.36, -0.2} })},
		repeat(20, tickInput{}),
		[]tickInput{with(tickInput{}, func(in *tickInput) { in.KnockbackAdd = &[3]float64{1.2, 0.5, 0.75} })},
		repeat(30, tickInput{}),
		[]tickInput{with(jumping(tickInput{}), func(in *tickInput) { in.KnockbackAdd = &[3]float64{-0.5, 0, 0} })},
		repeat(20, tickInput{}),
	)))

	jb := player("jump_boost", ground(), onFloor, seq(
		[]tickInput{jumping(tickInput{})}, repeat(39, tickInput{}),
		[]tickInput{with(tickInput{}, func(in *tickInput) { in.JumpBoost = &effectChange{} })}, repeat(30, tickInput{}),
		[]tickInput{with(tickInput{}, func(in *tickInput) { in.JumpBoost = &effectChange{ptr(int32(3))} })}, repeat(30, tickInput{}),
	))
	jb.JumpBoost = ptr(int32(1))
	out = append(out, jb)

	fast := player("speed_attribute", ground(), onFloor, seq(repeat(40, sprint("forward")), repeat(20, walk("backward"))))
	fast.Speed = ptr(0.2)
	fast.Look = &[2]float32{-120, 0}
	out = append(out, fast)

	fly := player("flying", ground(), [3]float64{0.5, 70, 0.5}, seq(
		[]tickInput{crouching(walk("forward"))}, repeat(20, tickInput{}),
		[]tickInput{standing(jumping(tickInput{}))}, repeat(20, tickInput{}),
	))
	fly.Flying = yes
	out = append(out, fly)

	ceiling := ground()
	ceiling.fill(-2, 65, 3, 2, 65, 6, ceiling.state(registry.BlockKindStoneSlab, "type", "top"))
	ceiling.fill(-2, 65, 8, 2, 65, 10, ceiling.state(registry.BlockKindStoneSlab, "type", "bottom"))
	out = append(out, player("low_ceiling", ceiling, [3]float64{0.5, 64, 4.5}, seq(
		[]tickInput{walk("forward")}, repeat(60, tickInput{}),
		[]tickInput{walk("backward")}, repeat(40, tickInput{}),
	)))

	glide := player("fall_flying", ground(), [3]float64{0.5, 100, 0.5}, seq(
		repeat(40, tickInput{}),
		[]tickInput{looking(tickInput{}, 20, -30)}, repeat(20, tickInput{}),
		[]tickInput{looking(tickInput{}, 40, 50)}, repeat(60, tickInput{}),
	))
	glide.FallFlying = yes
	glide.Look = &[2]float32{0, 20}
	glide.Velocity = &[3]float64{0, 0, 0.8}
	out = append(out, glide)

	web := ground()
	web.fill(-1, 64, 3, 1, 65, 4, block.Default(registry.BlockKindCobweb))
	web.fill(-3, 64, 7, 3, 64, 7, web.state(registry.BlockKindOakFence))
	out = append(out, player("cobweb_fence", web, onFloor, seq(
		repeat(40, walk("forward")), repeat(20, jumping(walk("forward"))),
	)))

	toggles := make([]tickInput, 80)
	for i := range toggles {
		toggles[i] = tickInput{Crouch: ptr(i%20 < 10)}
		if i%25 == 0 {
			toggles[i].Sprint = "forward"
		}
	}
	out = append(out, player("crouch_toggles", ground(), onFloor, toggles))

	zombieWorld := ground()
	zombieWorld.fill(-12, 64, 4, 12, 66, 4, stone)
	zombie := scenario{
		Name: "entity_zombie_velocity", Mode: "entity", Kind: ptr(uint32(registry.EntityKindZombie)),
		Start: [3]float64{0.5, 64.2, 0.5}, Chunks: sceneChunks(), Blocks: zombieWorld.list(),
		Velocity: &[3]float64{0.3, 0.5, 0.45}, Ticks: repeat(60, tickInput{}),
	}
	out = append(out, zombie)

	entityPool := scenario{
		Name: "entity_player_water", Mode: "entity", Kind: ptr(uint32(registry.EntityKindPlayer)),
		Start: [3]float64{2.5, 67, 0.5}, Chunks: sceneChunks(), Blocks: pool(water).list(),
		Velocity: &[3]float64{0.2, 0, -0.1}, Ticks: repeat(80, tickInput{}),
	}
	out = append(out, entityPool)

	return out
}
