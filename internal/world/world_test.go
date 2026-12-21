package world

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

func TestFindBlock(t *testing.T) {
	w := NewWorld(NewWorldName("overworld"), 384, -64, nil)
	partial := NewPartialChunkStorage(8)
	partial.Set(core.ChunkPos{}, NewChunk(), w.Chunks)
	partial.Set(core.ChunkPos{X: 1}, NewChunk(), w.Chunks)
	stone := BlockKindStates(registry.BlockKindStone)
	w.SetBlockState(core.BlockPos{X: 17}, block.Default(registry.BlockKindStone))
	w.SetBlockState(core.BlockPos{Y: 18}, block.Default(registry.BlockKindStone))
	if pos, ok := w.FindBlock(core.BlockPos{}, stone); !ok || pos != (core.BlockPos{X: 17}) {
		t.Fatalf("found %v %v", pos, ok)
	}
}

func TestFindBlocks(t *testing.T) {
	w := NewWorld(NewWorldName("overworld"), 384, -64, nil)
	partial := NewPartialChunkStorage(8)
	var positions []core.BlockPos
	for x := range int32(50) {
		positions = append(positions, core.BlockPos{X: x})
	}
	for _, pos := range positions {
		if !partial.Has(pos.ChunkPos()) {
			partial.Set(pos.ChunkPos(), NewChunk(), w.Chunks)
		}
		w.SetBlockState(pos, block.Default(registry.BlockKindStone))
	}
	got := slices.Collect(w.FindBlocks(core.BlockPos{}, BlockKindStates(registry.BlockKindStone)))
	if !slices.Equal(got, positions) {
		t.Fatalf("got %v", got)
	}
}

func TestFindBlockNextToChunkBorder(t *testing.T) {
	w := NewWorld(NewWorldName("overworld"), 384, -64, nil)
	partial := NewPartialChunkStorage(8)
	partial.Set(core.ChunkPos{X: -1}, NewChunk(), w.Chunks)
	partial.Set(core.ChunkPos{}, NewChunk(), w.Chunks)
	w.SetBlockState(core.BlockPos{X: -1}, block.Default(registry.BlockKindStone))
	w.SetBlockState(core.BlockPos{X: 15}, block.Default(registry.BlockKindStone))
	if pos, ok := w.FindBlock(core.BlockPos{}, BlockKindStates(registry.BlockKindStone)); !ok || pos != (core.BlockPos{X: -1}) {
		t.Fatalf("found %v %v", pos, ok)
	}
	if _, ok := w.FindBlock(core.BlockPos{}, BlockKindStates(registry.BlockKindDirt)); ok {
		t.Fatal("found dirt")
	}
}

func TestBlockStates(t *testing.T) {
	s := BlockKindStates(registry.BlockKindOakSlab)
	first, count := block.States(registry.BlockKindOakSlab)
	if s.Len() != count || !s.Contains(first) || s.Contains(first-1) || s.Contains(1<<30) {
		t.Fatal("oak slab states")
	}
	if !NewBlockStates().IsEmpty() {
		t.Fatal("empty")
	}
}

func TestChunkIterator(t *testing.T) {
	start := core.ChunkPos{X: 3, Z: -2}
	got := slices.Collect(NewChunkIterator(start, 4).All())
	if len(got) != 1+4+8+12 || got[0] != start {
		t.Fatalf("%d chunks", len(got))
	}
	seen := map[core.ChunkPos]bool{}
	last := uint32(0)
	for _, pos := range got {
		d := absDiff(pos.X, start.X) + absDiff(pos.Z, start.Z)
		if d < last || seen[pos] {
			t.Fatalf("%v out of order or repeated", pos)
		}
		seen[pos], last = true, d
	}
	if n := len(slices.Collect(NewChunkIterator(start, 1).All())); n != 0 {
		t.Fatalf("max distance 1 yields %d", n)
	}
}

func TestBlockIterator(t *testing.T) {
	start := core.BlockPos{X: 10, Y: 64, Z: -3}
	// Like azalea, it repeats positions with a zero coordinate and yields one
	// position of the next shell before it stops.
	seen := map[core.BlockPos]bool{}
	last := uint32(0)
	for pos := range NewBlockIterator(start, 3).All() {
		d := pos.Sub(start).LengthManhattan()
		if d < last || d > 4 {
			t.Fatalf("%v at %d after %d", pos, d, last)
		}
		if d <= 3 {
			seen[pos] = true
		}
		last = d
	}
	if len(seen) != 6+18+38 {
		t.Fatalf("%d blocks in shells 1 to 3", len(seen))
	}
}

func TestSquareChunkIterator(t *testing.T) {
	it := NewSquareChunkIterator(core.ChunkPos{X: 5, Z: 5}, 2)
	got := slices.Collect(it.All())
	if len(got) != 10 || got[0] != (core.ChunkPos{X: 6, Z: 5}) {
		t.Fatalf("got %v", got)
	}
	it = NewSquareChunkIterator(core.ChunkPos{}, 1)
	it.SetMaxDistance(2)
	if n := len(slices.Collect(it.All())); n != 10 {
		t.Fatalf("%d after SetMaxDistance", n)
	}
}

func TestWorldsShareAndForget(t *testing.T) {
	worlds := NewWorlds()
	name := NewWorldName("minecraft:overworld")
	a, err := worlds.GetOrInsert(name, 384, -64, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := worlds.GetOrInsert(name, 256, 0, nil)
	var mismatch *DimensionMismatchError
	if b != a || !errors.As(err, &mismatch) {
		t.Fatalf("a mismatched join gets the existing world and an error: %v", err)
	}
	nether, _ := worlds.GetOrInsert(NewWorldName("the_nether"), 256, 0, nil)
	if names := worlds.Names(); len(names) != 2 || names[0].String() != "minecraft:overworld" {
		t.Fatalf("names %v", names)
	}
	worlds.Release(a)
	if worlds.Get(name) != a {
		t.Fatal("the world stays while a bot is in it")
	}
	worlds.Release(b)
	if worlds.Get(name) != nil {
		t.Fatal("the world goes with the last bot")
	}
	worlds.Release(nether)
	if c, _ := worlds.GetOrInsert(name, 384, -64, nil); c == a || c.Height() != 384 || c.MinY() != -64 {
		t.Fatal("a new world after the old one went")
	}
}

func TestEntityIndexes(t *testing.T) {
	w := NewWorld(NewWorldName("overworld"), 384, -64, nil)
	e := Entity(7)
	chunk := core.ChunkPos{X: 1, Z: 2}
	w.SetEntityID(42, e)
	w.AddEntityToChunk(chunk, e)
	w.AddEntityToChunk(chunk, Entity(8))
	if got, ok := w.EntityByID(42); !ok || got != e {
		t.Fatal("by id")
	}
	if got := w.EntitiesInChunk(chunk); !slices.Equal(got, []Entity{7, 8}) {
		t.Fatalf("in chunk %v", got)
	}
	w.MoveEntity(e, chunk, core.ChunkPos{X: 2, Z: 2})
	if got := w.EntitiesInChunk(core.ChunkPos{X: 2, Z: 2}); !slices.Equal(got, []Entity{7}) {
		t.Fatalf("moved %v", got)
	}
	w.RemoveEntity(e, 42, core.ChunkPos{X: 2, Z: 2})
	if _, ok := w.EntityByID(42); ok || len(w.EntitiesInChunk(core.ChunkPos{X: 2, Z: 2})) != 0 {
		t.Fatal("removed")
	}
	if !w.RemoveEntityFromChunk(chunk, Entity(8)) || w.RemoveEntityFromChunk(chunk, Entity(8)) {
		t.Fatal("remove from chunk")
	}
	w.SetEntityID(1, 9)
	w.RemoveEntityID(1)
	if _, ok := w.EntityByID(1); ok {
		t.Fatal("remove id")
	}
}

func TestEntityUpdatesInSharedWorlds(t *testing.T) {
	w := NewWorld(NewWorldName("overworld"), 384, -64, nil)
	pig := Entity(100)
	const id = core.MinecraftEntityID(55)
	a := NewPartialWorld(8, Entity(1))
	b := NewPartialWorld(8, Entity(2))

	if !w.ShouldApplyEntityUpdate(&a.EntityInfos, pig, id, false) {
		t.Fatal("the first update to a new entity applies")
	}
	w.StartInStep(&b.EntityInfos, pig, id)
	applied := 0
	for range 5 {
		for _, p := range []*PartialWorld{a, b} {
			if w.ShouldApplyEntityUpdate(&p.EntityInfos, pig, id, false) {
				applied++
			}
		}
	}
	if applied != 5 {
		t.Fatalf("each update applies once, applied %d", applied)
	}
	a.EntityInfos.Forget(id)
	for range 3 {
		if !w.ShouldApplyEntityUpdate(&b.EntityInfos, pig, id, false) {
			t.Fatal("b takes over once a stops getting updates")
		}
	}

	c := NewPartialWorld(8, Entity(3))
	w.StartInStep(&c.EntityInfos, pig, id)
	cApplied := 0
	for range 4 {
		bApplied := w.ShouldApplyEntityUpdate(&b.EntityInfos, pig, id, false)
		if w.ShouldApplyEntityUpdate(&c.EntityInfos, pig, id, false) {
			cApplied++
		}
		if !bApplied {
			t.Fatal("b is in step")
		}
	}
	if cApplied != 0 {
		t.Fatal("a bot that started in step behind b does not apply what b applied")
	}
	d := NewPartialWorld(8, Entity(4))
	if !w.ShouldApplyEntityUpdate(&d.EntityInfos, pig, id, false) || w.ShouldApplyEntityUpdate(&b.EntityInfos, pig, id, false) {
		t.Fatal("a bot with no count is taken to be in step")
	}

	if !w.ShouldApplyEntityUpdate(&a.EntityInfos, Entity(1), 9, true) {
		t.Fatal("a bot always updates itself")
	}
	if w.ShouldApplyEntityUpdate(&a.EntityInfos, Entity(2), 10, true) {
		t.Fatal("a bot never updates another bot")
	}
	w.RemoveEntity(pig, id, core.ChunkPos{})
	if _, ok := w.UpdatesReceived(pig); ok {
		t.Fatal("the count goes with the entity")
	}
}

func TestEntityUpdatesConcurrent(t *testing.T) {
	w := NewWorld(NewWorldName("overworld"), 384, -64, nil)
	pig := Entity(100)
	const id = core.MinecraftEntityID(55)
	bots := make([]*PartialWorld, 8)
	for i := range bots {
		bots[i] = NewPartialWorld(8, Entity(i+1))
	}
	w.ShouldApplyEntityUpdate(&bots[0].EntityInfos, pig, id, false)
	for _, b := range bots[1:] {
		w.StartInStep(&b.EntityInfos, pig, id)
	}
	const updates = 500
	var mu sync.Mutex
	applied := 0
	var wg sync.WaitGroup
	for _, b := range bots {
		wg.Go(func() {
			n := 0
			for range updates {
				if w.ShouldApplyEntityUpdate(&b.EntityInfos, pig, id, false) {
					n++
				}
			}
			mu.Lock()
			applied += n
			mu.Unlock()
		})
	}
	wg.Wait()
	if got, _ := w.UpdatesReceived(pig); applied != updates || got != uint32(applied+1) {
		t.Fatalf("applied %d, world count %d", applied, got)
	}
}

func TestChunkSnapshotDuringMove(t *testing.T) {
	w := NewWorld(NewWorldName("overworld"), 384, -64, nil)
	from, to := core.ChunkPos{}, core.ChunkPos{X: 1}
	w.AddEntityToChunk(from, 8)
	w.AddEntityToChunk(from, 3)
	w.AddEntityToChunk(from, 8)
	w.EntitiesInChunk(from)[0] = 99
	var visited []Entity
	w.ForEachEntityInChunk(from, func(e Entity) {
		visited = append(visited, e)
		if e == 3 {
			w.MoveEntity(8, from, to)
			w.AddEntityToChunk(from, 1)
		}
	})
	if !slices.Equal(visited, []Entity{3, 8}) {
		t.Fatalf("iteration changed: %v", visited)
	}
	if got := w.EntitiesInChunk(from); !slices.Equal(got, []Entity{1, 3}) {
		t.Fatal(got)
	}
	if got := w.EntitiesInChunk(to); !slices.Equal(got, []Entity{8}) {
		t.Fatal(got)
	}
}
