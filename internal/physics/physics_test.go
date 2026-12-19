package physics

import (
	"slices"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

func testWorld(chunks ...core.ChunkPos) *world.World {
	s := world.NewDefaultChunkStorage()
	for _, c := range chunks {
		s.Upsert(c, world.NewChunk())
	}
	return world.NewWorldWithChunks(world.NewWorldName("minecraft:overworld"), s, nil)
}

func mustState(t testing.TB, kind registry.BlockKind, props map[string]string) block.State {
	t.Helper()
	s, ok := block.Lookup(kind, props)
	if !ok {
		t.Fatalf("no state %v %v", kind, props)
	}
	return s
}

func setBlock(t testing.TB, w *world.World, x, y, z int32, s block.State) {
	t.Helper()
	if _, ok := w.SetBlockState(core.BlockPos{X: x, Y: y, Z: z}, s); !ok {
		t.Fatalf("chunk at %d %d %d is not loaded", x, y, z)
	}
}

// waterState is water holding amount eighths, as azalea's
// to_or_from_legacy_fluid_level converts it.
func waterState(t testing.TB, amount int) block.State {
	t.Helper()
	p, _ := block.PropertyOf(registry.BlockKindWater, "level")
	s, ok := block.Default(registry.BlockKindWater).WithInt(p, max(8-amount, 0))
	if !ok {
		t.Fatalf("no water with amount %d", amount)
	}
	return s
}

// gameTickThenUpdate is the order azalea's physics tests run the schedules
// in.
func gameTickThenUpdate(env Env, b *Body) {
	GameTick(env, b)
	Update(env, b)
}

func TestGravity(t *testing.T) {
	env := Env{World: testWorld(core.ChunkPos{})}
	b := NewEntity(registry.EntityKindZombie, core.Vec3{Y: 70})
	Update(env, b)
	gameTickThenUpdate(env, b)
	if b.Position.Y != 70 {
		t.Fatalf("y = %v after the first tick, want 70", b.Position.Y)
	}
	if !(b.Physics.Velocity.Y < 0) {
		t.Fatalf("velocity y = %v after the first tick, want negative", b.Physics.Velocity.Y)
	}
	gameTickThenUpdate(env, b)
	if !(b.Position.Y < 70) {
		t.Fatalf("y = %v didn't go down after physics steps", b.Position.Y)
	}
}

func TestCollision(t *testing.T) {
	w := testWorld(core.ChunkPos{})
	env := Env{World: w}
	b := NewEntity(registry.EntityKindPlayer, core.Vec3{X: 0.5, Y: 70, Z: 0.5})
	setBlock(t, w, 0, 69, 0, block.Default(registry.BlockKindStone))
	Update(env, b)
	gameTickThenUpdate(env, b)
	if b.Position.Y != 70 || !(b.Physics.Velocity.Y < 0) {
		t.Fatalf("after one tick y = %v, velocity y = %v", b.Position.Y, b.Physics.Velocity.Y)
	}
	gameTickThenUpdate(env, b)
	if b.Position.Y != 70 {
		t.Fatalf("y = %v after colliding, want 70", b.Position.Y)
	}
}

// TestFallOnto is azalea's slab, top slab, weird wall and negative
// coordinates weird wall collision tests.
func TestFallOnto(t *testing.T) {
	slab := func(kind string) block.State {
		return mustState(t, registry.BlockKindStoneSlab, map[string]string{"type": kind, "waterlogged": "false"})
	}
	lowWall := mustState(t, registry.BlockKindCobblestoneWall, map[string]string{
		"east": "low", "north": "low", "south": "low", "west": "low", "up": "false", "waterlogged": "false",
	})
	for _, c := range []struct {
		name  string
		chunk core.ChunkPos
		start core.Vec3
		block core.BlockPos
		state block.State
		want  float64
	}{
		{"slab", core.ChunkPos{}, core.Vec3{X: 0.5, Y: 71, Z: 0.5}, core.BlockPos{Y: 69}, slab("bottom"), 69.5},
		{"top slab", core.ChunkPos{}, core.Vec3{X: 0.5, Y: 71, Z: 0.5}, core.BlockPos{Y: 69}, slab("top"), 70},
		{"weird wall", core.ChunkPos{}, core.Vec3{X: 0.5, Y: 73, Z: 0.5}, core.BlockPos{Y: 69}, lowWall, 70.5},
		{"negative weird wall", core.ChunkPos{X: -1, Z: -1}, core.Vec3{X: -7.5, Y: 73, Z: -7.5}, core.BlockPos{X: -8, Y: 69, Z: -8}, lowWall, 70.5},
	} {
		w := testWorld(c.chunk)
		env := Env{World: w}
		b := NewEntity(registry.EntityKindPlayer, c.start)
		setBlock(t, w, c.block.X, c.block.Y, c.block.Z, c.state)
		for range 20 {
			gameTickThenUpdate(env, b)
		}
		if b.Position.Y != c.want {
			t.Errorf("%s: y = %v, want %v", c.name, b.Position.Y, c.want)
		}
	}
}

func TestSpawnAndUnloadWorld(t *testing.T) {
	s := world.NewDefaultChunkStorage()
	chunk := s.Upsert(core.ChunkPos{X: -1, Z: -1}, world.NewChunk())
	env := Env{World: world.NewWorldWithChunks(world.NewWorldName("minecraft:overworld"), s, nil)}
	b := NewEntity(registry.EntityKindPlayer, core.Vec3{X: -7.5, Y: 73, Z: -7.5})
	gameTickThenUpdate(env, b)
	s.Release(chunk)
	gameTickThenUpdate(env, b)
	if b.InLoadedChunk {
		t.Fatal("the body should have left the loaded chunks")
	}
}

func TestAfkPool(t *testing.T) {
	w := testWorld(core.ChunkPos{})
	env := Env{World: w}
	stone := block.Default(registry.BlockKindStone)
	sign := mustState(t, registry.BlockKindOakSign, map[string]string{"rotation": "0", "waterlogged": "false"})

	y := int32(69)
	for _, p := range [][2]int32{{1, 1}, {2, 1}, {3, 1}, {3, 2}, {3, 3}, {2, 3}, {1, 3}, {1, 2}} {
		setBlock(t, w, p[0], y, p[1], stone)
	}
	y++
	for _, p := range [][2]int32{
		{1, 0}, {2, 0}, {3, 0}, {0, 1}, {0, 2}, {0, 3}, {1, 4}, {2, 4}, {3, 4}, {4, 1}, {4, 2}, {4, 3}, {2, 2},
	} {
		setBlock(t, w, p[0], y, p[1], stone)
	}
	setBlock(t, w, 1, y, 1, sign)
	for _, c := range []struct{ x, z, amount int32 }{
		{1, 2, 8}, {1, 3, 7}, {2, 3, 6}, {3, 3, 5}, {3, 2, 4}, {3, 1, 3}, {2, 1, 2},
	} {
		setBlock(t, w, c.x, y, c.z, waterState(t, int(c.amount)))
	}
	y++
	setBlock(t, w, 1, y, 1, waterState(t, 8))
	setBlock(t, w, 2, y, 1, sign)

	b := NewEntity(registry.EntityKindPlayer, core.Vec3{X: 3.5, Y: 70, Z: 1.5})
	var visited []core.BlockPos
	loops := 0
	for range 300 {
		gameTickThenUpdate(env, b)
		pos := b.Position.BlockPos()
		if !slices.Contains(visited, pos) {
			visited = append(visited, pos)
			if len(visited) == 8 {
				loops++
				visited = visited[:0]
			}
		}
	}
	want := []core.BlockPos{{X: 3, Y: 70, Z: 2}, {X: 3, Y: 70, Z: 1}, {X: 2, Y: 70, Z: 1}, {X: 1, Y: 70, Z: 1}}
	if !slices.Equal(visited, want) || loops != 1 {
		t.Fatalf("visited %v after %d loops, want %v after 1", visited, loops, want)
	}
}
