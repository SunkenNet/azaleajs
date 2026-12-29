package pathfinder

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// landscape is a random piece of land to search: hills, pools, walls, rooms
// without a door, holes, and blocks that are only half in the way.
type landscape struct {
	w    *world.World
	size int32
}

const landscapeFloor = 57

func newLandscape(t testing.TB, r *rand.Rand, chunks int32) landscape {
	t.Helper()
	partial := world.NewPartialChunkStorage(8)
	storage := world.NewDefaultChunkStorage()
	for x := range chunks {
		for z := range chunks {
			partial.Set(core.ChunkPos{X: x, Z: z}, world.NewChunk(), storage)
		}
	}
	t.Cleanup(func() { _ = partial })

	size := chunks * 16
	stone := block.Default(registry.BlockKindStone)
	set := func(x, y, z int32, state block.State) {
		if x >= 0 && z >= 0 && x < size && z < size {
			storage.SetBlockState(bp(x, y, z), state)
		}
	}
	height := func(x, z int32) int32 {
		return 61 + int32(2.5*math.Sin(float64(x)/7)+2.5*math.Cos(float64(z)/6))
	}
	for x := range size {
		for z := range size {
			for y := int32(landscapeFloor); y <= height(x, z); y++ {
				set(x, y, z, stone)
			}
		}
	}
	odd := []block.State{
		parityState(t, "smooth_stone_slab[type=bottom,waterlogged=false]"),
		parityState(t, "oak_fence[east=false,north=false,south=false,waterlogged=false,west=false]"),
		block.Default(registry.BlockKindCobweb), block.Default(registry.BlockKindShortGrass),
		block.Default(registry.BlockKindOakStairs), block.Default(registry.BlockKindGravel),
		block.Default(registry.BlockKindLava), block.Default(registry.BlockKindMagmaBlock),
		block.Default(registry.BlockKindWater), stone,
	}
	for range size * size / 12 {
		x, z := r.Int32N(size), r.Int32N(size)
		set(x, height(x, z)+1+r.Int32N(3), z, odd[r.IntN(len(odd))])
	}
	for range size / 6 {
		x, z, wide, deep := r.Int32N(size), r.Int32N(size), 1+r.Int32N(6), 1+r.Int32N(6)
		switch y := height(x, z); r.IntN(4) {
		case 0: // a pool
			for dx := range wide {
				for dz := range deep {
					for dy := range 1 + r.Int32N(3) {
						set(x+dx, height(x+dx, z+dz)-dy, z+dz, block.Default(registry.BlockKindWater))
					}
				}
			}
		case 1: // a hole
			for dx := range wide {
				for dz := range deep {
					for dy := int32(landscapeFloor); dy <= y+6; dy++ {
						set(x+dx, dy, z+dz, 0)
					}
				}
			}
		default: // a room, with a door at times
			door := r.IntN(3) == 0
			for dx := -wide; dx <= wide; dx++ {
				for dz := -deep; dz <= deep; dz++ {
					for dy := int32(0); dy < 5; dy++ {
						state := block.State(0)
						if dx == -wide || dx == wide || dz == -deep || dz == deep || dy == 0 || dy == 4 {
							state = stone
						}
						if door && dx == wide && dz == 0 && (dy == 1 || dy == 2) {
							state = 0
						}
						set(x+dx, y+dy, z+dz, state)
					}
				}
			}
		}
	}
	return landscape{w: world.NewWorldWithChunks(world.NewWorldName("minecraft:overworld"), storage, nil), size: size}
}

// stand is a position a bot could be at.
func (l landscape) stand(r *rand.Rand) core.BlockPos {
	view := NewCachedWorld(l.w, core.BlockPos{})
	defer view.Release()
	for {
		p := bp(r.Int32N(l.size), landscapeFloor+1+r.Int32N(14), r.Int32N(l.size))
		if view.IsStandable(RelBlockPosFromOrigin(core.BlockPos{}, p)) {
			return p
		}
	}
}

func randomGoal(r *rand.Rand, l landscape) NearbyGoal {
	// up to eight blocks out of the land, where nothing is loaded
	at := bp(r.Int32N(l.size+16)-8, landscapeFloor-2+r.Int32N(20), r.Int32N(l.size+16)-8)
	if r.IntN(2) == 0 {
		at = l.stand(r)
	}
	switch r.IntN(5) {
	case 0:
		return BlockPosGoal{at}
	case 1:
		return XZGoal{X: at.X, Z: at.Z}
	}
	return RadiusGoal{Pos: at.Center(), Radius: []float32{0.5, 1, 2, 3.5, 6}[r.IntN(5)]}
}

// TestADeadEndHasTheAnswerOfTheWholeSearch compares searches that may stop
// at a dead end with ones that open every node there is.
func TestADeadEndHasTheAnswerOfTheWholeSearch(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	opened, whole, partial, stopped := 0, 0, 0, 0
	for round := range 60 {
		mining := round%6 == 0
		chunks := int32(4)
		if mining {
			chunks = 2
		}
		land := newLandscape(t, r, chunks)
		cache := NewMiningCache(nil)
		if mining {
			cache = NewMiningCache(parityMenu([]registry.ItemKind{registry.ItemKindStonePickaxe}))
		}
		for range 8 {
			opts := NewOpts()
			opts.AllowMining = mining
			ctx := CalculatePathCtx{Start: land.stand(r), Goal: randomGoal(r, land), World: land.w, Mining: cache, Opts: opts}
			if r.IntN(3) == 0 { // in a wall, under one, in the air
				ctx.Start.Y += r.Int32N(5) - 2
			}
			search := func(atDeadEnd deadEndCheck) Path {
				view := NewCachedWorld(land.w, ctx.Start)
				defer view.Release()
				return aStar(
					OriginRelBlockPos(ctx.Start),
					func(n RelBlockPos) float32 { return ctx.Goal.Heuristic(n.Apply(ctx.Start)) },
					newSuccessorsCaller(view, cache, DefaultMove).call,
					func(n RelBlockPos) bool { return ctx.Goal.Success(n.Apply(ctx.Start)) },
					TimeoutNodes(math.MaxInt), TimeoutNodes(math.MaxInt), nil, atDeadEnd,
				)
			}
			want := search(nil)
			d := newDeadEnd(&ctx)
			got := search(d.check)
			d.release()
			if got.IsPartial != want.IsPartial || got.Cost != want.Cost || !slices.Equal(got.Movements, want.Movements) {
				t.Fatalf("round %d, from %v to %+v, mining %v: a dead end after %d nodes gives %+v, all %d nodes give %+v",
					round, ctx.Start, ctx.Goal, mining, got.NumNodes, got, want.NumNodes, want)
			}
			if want.IsPartial {
				partial++
				opened += got.NumNodes
				whole += want.NumNodes
			}
			if got.NumNodes < want.NumNodes {
				stopped++
			}
		}
	}
	t.Logf("%d searches without a path, %d stopped early: %d nodes instead of %d", partial, stopped, opened, whole)
	if stopped < 50 {
		t.Errorf("only %d searches stopped early", stopped)
	}
}

// TestEveryMoveFitsTheDeadEndProof checks what the proof takes for granted
// about the moves: where one can start and end, and that it costs at least
// what Floor goes down by.
func TestEveryMoveFitsTheDeadEndProof(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	moves := map[string]int{}
	for round := range 12 {
		land := newLandscape(t, r, 2)
		cache := NewMiningCache(nil)
		if round%3 == 0 {
			cache = NewMiningCache(parityMenu([]registry.ItemKind{registry.ItemKindDiamondPickaxe}))
		}
		var goals []NearbyGoal
		for range 12 {
			goals = append(goals, randomGoal(r, land))
		}
		origin := land.stand(r)
		view := NewCachedWorld(land.w, origin)
		d := deadEnd{view: view, mining: cache.CanMine()}
		for x := int32(-1); x <= land.size; x++ {
			for z := int32(-1); z <= land.size; z++ {
				for y := int32(landscapeFloor - 2); y < landscapeFloor+20; y++ {
					from := RelBlockPosFromOrigin(origin, bp(x, y, z))
					if !d.mayEnd(from) {
						continue
					}
					for _, edge := range CallSuccessorsFn(view, cache, DefaultMove, from) {
						to := edge.Target
						moves[edge.Move.Name]++
						if !slices.Contains(approaches, RelBlockPos{X: from.X - to.X, Y: from.Y - to.Y, Z: from.Z - to.Z}) {
							t.Fatalf("%s from %v to %v is not among the approaches", edge.Move.Name, from, to)
						}
						if !d.mayEnd(to) {
							t.Fatalf("%s from %v ends at %v, where no move may end", edge.Move.Name, from, to)
						}
						for _, goal := range goals {
							if down := goal.Floor(from.Apply(origin)) - goal.Floor(to.Apply(origin)); down > edge.Cost+0.001 {
								t.Fatalf("%s from %v to %v costs %v, but the floor of %+v goes down by %v", edge.Move.Name, from, to, edge.Cost, goal, down)
							}
						}
					}
				}
			}
		}
		view.Release()
	}
	if len(moves) < 7 {
		t.Errorf("only the moves %v", moves)
	}
}

// TestAWideGoalIsNotScanned has goals with too many positions to look at.
func TestAWideGoalIsNotScanned(t *testing.T) {
	land := newLandscape(t, rand.New(rand.NewPCG(7, 8)), 1)
	view := NewCachedWorld(land.w, core.BlockPos{})
	defer view.Release()
	for _, radius := range []float32{40, 1e4, 1e30, float32(math.Inf(1)), float32(math.NaN())} {
		d := deadEnd{view: view, ctx: &CalculatePathCtx{World: land.w}, goal: RadiusGoal{Pos: core.Vec3{Y: 64}, Radius: radius}}
		if _, ok := d.near(0, true, &nodeIndex{}); ok {
			t.Errorf("a goal of radius %v is scanned", radius)
		}
	}
}

func TestWithinHoldsEverythingNear(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for range 60 {
		center := bp(r.Int32N(40)-20, r.Int32N(40)-20, r.Int32N(40)-20)
		for _, goal := range []NearbyGoal{
			BlockPosGoal{center}, XZGoal{X: center.X, Z: center.Z},
			RadiusGoal{Pos: core.Vec3{X: float64(center.X) + r.Float64(), Y: float64(center.Y) + r.Float64(), Z: float64(center.Z) + r.Float64()}, Radius: 5 * r.Float32()},
		} {
			h := 30 * r.Float32()
			box := goal.Within(h)
			for x := center.X - 12; x <= center.X+12; x++ {
				for y := center.Y - 12; y <= center.Y+12; y++ {
					for z := center.Z - 12; z <= center.Z+12; z++ {
						p := bp(x, y, z)
						inside := x >= box.Lo.X && y >= box.Lo.Y && z >= box.Lo.Z && x <= box.Hi.X && y <= box.Hi.Y && z <= box.Hi.Z
						if !inside && (goal.Success(p) || goal.Heuristic(p) < h) {
							t.Fatalf("%+v within %v is %+v, which leaves out %v", goal, h, box, p)
						}
						if goal.Floor(p) > goal.Heuristic(p) {
							t.Fatalf("%+v: floor %v of %v is above its heuristic %v", goal, goal.Floor(p), p, goal.Heuristic(p))
						}
					}
				}
			}
		}
	}
}
