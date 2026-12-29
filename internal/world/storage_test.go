package world

import (
	"math/rand/v2"
	"slices"
	"sync"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

func TestOutOfBoundsY(t *testing.T) {
	storage := NewDefaultChunkStorage()
	partial := NewPartialChunkStorage(8)
	partial.Set(core.ChunkPos{}, NewChunk(), storage)
	for _, tc := range []struct {
		y  int32
		ok bool
	}{{319, true}, {320, false}, {338, false}, {-64, true}, {-65, false}} {
		if _, ok := storage.GetBlockState(core.BlockPos{Y: tc.y}); ok != tc.ok {
			t.Errorf("y %d: ok %v", tc.y, ok)
		}
	}
}

func TestChunkPosFromIndex(t *testing.T) {
	p := NewPartialChunkStorage(5)
	p.UpdateViewCenter(core.ChunkPos{X: 0, Z: -1})
	pos := core.ChunkPos{X: 2, Z: -1}
	if got := p.ChunkPosFromIndex(p.IndexFromChunkPos(pos)); got != pos {
		t.Fatalf("got %v", got)
	}
	for x := int32(-5); x <= 5; x++ {
		for z := int32(-6); z <= 4; z++ {
			pos := core.ChunkPos{X: x, Z: z}
			if !p.InRange(pos) {
				t.Fatalf("%v out of range", pos)
			}
		}
	}
	if p.InRange(core.ChunkPos{X: 6, Z: -1}) || p.InRange(core.ChunkPos{X: 0, Z: 5}) {
		t.Error("range")
	}
}

func TestSetGetAcrossSectionsAndNegativeCoordinates(t *testing.T) {
	storage := NewDefaultChunkStorage()
	partial := NewPartialChunkStorage(4)
	for x := int32(-2); x <= 1; x++ {
		for z := int32(-2); z <= 1; z++ {
			partial.Set(core.ChunkPos{X: x, Z: z}, NewChunk(), storage)
		}
	}
	stone := block.Default(registry.BlockKindStone)
	dirt := block.Default(registry.BlockKindDirt)
	var placed []core.BlockPos
	for _, x := range []int32{-17, -16, -1, 0, 15, 16} {
		for _, y := range []int32{-64, -49, -48, -17, -16, -1, 0, 15, 16, 319} {
			for _, z := range []int32{-32, -1, 0, 31} {
				pos := core.BlockPos{X: x, Y: y, Z: z}
				state := stone
				if (x+y+z)&1 == 0 {
					state = dirt
				}
				prev, ok := storage.SetBlockState(pos, state)
				if !ok || prev != 0 {
					t.Fatalf("set %v: %v %v", pos, prev, ok)
				}
				placed = append(placed, pos)
			}
		}
	}
	for _, pos := range placed {
		want := stone
		if (pos.X+pos.Y+pos.Z)&1 == 0 {
			want = dirt
		}
		if got, ok := storage.GetBlockState(pos); !ok || got != want {
			t.Fatalf("get %v = %v %v", pos, got, ok)
		}
		for _, n := range []core.BlockPos{pos.Up(1), pos.Down(1)} {
			if got, ok := storage.GetBlockState(n); ok && got != 0 && !slices.Contains(placed, n) {
				t.Fatalf("neighbour %v of %v reads %v", n, pos, got)
			}
		}
	}
	c := storage.Get(core.ChunkPos{X: -2, Z: -2})
	c.Read(func(chunk *Chunk) {
		if chunk.Sections[0].BlockCount == 0 || chunk.Sections[SectionIndex(-17, -64)].BlockCount == 0 {
			t.Error("block counts of sections at negative y")
		}
	})
	if _, ok := storage.SetBlockState(core.BlockPos{Y: 320}, stone); ok {
		t.Error("set above the world")
	}
	if _, ok := storage.SetBlockState(core.BlockPos{X: 100, Y: 0}, stone); ok {
		t.Error("set in an unloaded chunk")
	}
	if fluid, ok := storage.GetFluidState(core.BlockPos{Y: 5}); !ok || !fluid.IsEmpty() {
		t.Error("fluid of air")
	}
	if biome, ok := storage.GetBiome(core.BlockPos{X: -1, Y: -64, Z: -1}); !ok || biome != 0 {
		t.Error("biome")
	}
}

func TestSharedStorageAcrossPartials(t *testing.T) {
	storage := NewDefaultChunkStorage()
	a := NewPartialChunkStorage(2)
	b := NewPartialChunkStorage(2)
	pos := core.ChunkPos{X: 1, Z: -1}
	stone := block.Default(registry.BlockKindStone)

	a.Set(pos, NewChunk(), storage)
	if !b.LimitedSet(pos, storage.Get(pos)) {
		t.Fatal("b references a's chunk")
	}
	if a.LimitedGet(pos) != b.LimitedGet(pos) || storage.Len() != 1 {
		t.Fatal("one shared chunk")
	}
	b.SetBlockState(core.BlockPos{X: 20, Y: 70, Z: -5}, stone, storage)
	if got, _ := a.LimitedGet(pos).GetBlockState(core.ChunkBlockPos{X: 4, Y: 70, Z: 11}); got != stone {
		t.Fatal("a sees b's change")
	}

	a.Unload(pos)
	if storage.Get(pos) == nil || a.Has(pos) || !b.Has(pos) {
		t.Fatal("the chunk stays while b holds it")
	}
	b.Unload(pos)
	if storage.Get(pos) != nil || storage.Len() != 0 {
		t.Fatal("the chunk goes with the last reference")
	}
	if _, ok := storage.GetBlockState(core.BlockPos{X: 20, Y: 70, Z: -5}); ok {
		t.Fatal("an unloaded chunk reads")
	}

	a.Set(pos, NewChunk(), storage)
	b.Set(pos, NewChunk(), storage)
	if a.LimitedGet(pos) != b.LimitedGet(pos) {
		t.Fatal("a second upsert replaces the shared chunk in place")
	}
	far := core.ChunkPos{X: pos.X + int32(a.ViewRange()), Z: pos.Z}
	a.UpdateViewCenter(core.ChunkPos{X: far.X - 1, Z: far.Z})
	a.Set(far, NewChunk(), storage)
	if a.Has(pos) || storage.Get(pos) == nil || storage.Get(far) == nil {
		t.Fatal("a chunk a view range away takes the slot and drops a's reference")
	}
	b.Reset()
	if storage.Get(pos) != nil || storage.Len() != 1 {
		t.Fatal("reset drops every reference")
	}
	stale := storage.Get(far)
	a.Reset()
	b.UpdateViewCenter(far)
	if storage.Len() != 0 || b.LimitedSet(far, stale) {
		t.Fatal("a chunk that went cannot be referenced again")
	}
}

func TestReceiveChunkSharesParsedChunks(t *testing.T) {
	storage := NewDefaultChunkStorage()
	a := NewPartialChunkStorage(3)
	b := NewPartialChunkStorage(3)
	pos := core.ChunkPos{X: 2, Z: 2}
	chunk := NewChunk()
	chunk.SetBlockState(core.ChunkBlockPos{X: 1, Y: 1, Z: 1}, block.Default(registry.BlockKindStone), -64)
	var sections buf.Writer
	for i := range chunk.Sections {
		chunk.Sections[i].Write(&sections)
	}
	d := ChunkData{Buffer: sections.B}
	if err := a.ReceiveChunk(pos, d, storage, BiomeStrategy(0)); err != nil {
		t.Fatal(err)
	}
	if err := b.ReceiveChunk(pos, ChunkData{Buffer: []byte{0xff}}, storage, BiomeStrategy(0)); err != nil {
		t.Fatalf("b parses again: %v", err)
	}
	if a.LimitedGet(pos) == nil || a.LimitedGet(pos) != b.LimitedGet(pos) {
		t.Fatal("b shares a's chunk")
	}
	if err := a.ReceiveChunk(pos, ChunkData{Buffer: []byte{0xff}}, storage, BiomeStrategy(0)); err == nil {
		t.Fatal("a bot that holds the chunk parses the new one")
	}
	if err := a.ReceiveChunk(core.ChunkPos{X: 50}, d, storage, BiomeStrategy(0)); err != nil || storage.Len() != 1 {
		t.Fatal("a chunk out of range is ignored")
	}
	if err := a.ReplaceWithPacketData(core.ChunkPos{X: 3, Z: 2}, sections.B, nil, storage, BiomeStrategy(0)); err != nil || storage.Len() != 2 {
		t.Fatal(err)
	}
}

func TestConcurrentReadersAndWriter(t *testing.T) {
	storage := NewDefaultChunkStorage()
	partials := make([]*PartialChunkStorage, 4)
	for i := range partials {
		partials[i] = NewPartialChunkStorage(4)
	}
	for x := int32(-2); x < 2; x++ {
		for z := int32(-2); z < 2; z++ {
			partials[0].Set(core.ChunkPos{X: x, Z: z}, NewChunk(), storage)
		}
	}
	stone := block.Default(registry.BlockKindStone)
	var wg sync.WaitGroup
	for i, p := range partials {
		wg.Go(func() {
			for n := range 2000 {
				pos := core.BlockPos{X: int32(n%64) - 32, Y: int32(n%384) - 64, Z: int32(n*7%64) - 32}
				if s, ok := storage.GetBlockState(pos); ok && s != 0 && s != stone {
					t.Errorf("reader %d saw %v", i, s)
					return
				}
				if i > 0 && n%50 == 0 {
					cp := pos.ChunkPos()
					p.LimitedSet(cp, storage.Get(cp))
					p.Unload(cp)
				}
			}
		})
	}
	wg.Go(func() {
		for n := range 4000 {
			pos := core.BlockPos{X: int32(n%64) - 32, Y: int32(n%384) - 64, Z: int32(n*3%64) - 32}
			state := stone
			if n%3 == 0 {
				state = 0
			}
			storage.SetBlockState(pos, state)
		}
	})
	wg.Wait()
	if storage.Len() != 16 {
		t.Fatalf("%d chunks", storage.Len())
	}
}

// ReadBlocks agrees with GetBlockState across chunk borders, unloaded chunks
// and the world's top and bottom.
func TestReadBlocksMatchesGetBlockState(t *testing.T) {
	storage := NewDefaultChunkStorage()
	partial := NewPartialChunkStorage(4)
	for x := int32(-1); x <= 1; x++ {
		for z := int32(-1); z <= 0; z++ {
			partial.Set(core.ChunkPos{X: x, Z: z}, NewChunk(), storage)
		}
	}
	rng := rand.New(rand.NewPCG(7, 8))
	for range 20000 {
		pos := core.BlockPos{X: rng.Int32N(48) - 16, Y: rng.Int32N(384) - 64, Z: rng.Int32N(32) - 16}
		if rng.IntN(2) == 0 {
			pos.Y = rng.Int32N(12) - 64
		}
		storage.SetBlockState(pos, block.State(rng.IntN(500)))
	}
	for range 5000 {
		lo := core.BlockPos{X: rng.Int32N(60) - 25, Y: rng.Int32N(400) - 72, Z: rng.Int32N(50) - 25}
		if rng.IntN(2) == 0 {
			lo.Y = rng.Int32N(16) - 72
		}
		hi := core.BlockPos{X: lo.X + rng.Int32N(20), Y: lo.Y + rng.Int32N(6), Z: lo.Z + rng.Int32N(20)}
		got := make([]block.State, int(hi.X-lo.X+1)*int(hi.Y-lo.Y+1)*int(hi.Z-lo.Z+1))
		got[0] = 1
		missing := []block.State{0, 1, 1 << 31}[rng.IntN(3)]
		storage.ReadBlocks(lo, hi, missing, got)
		i := 0
		for z := lo.Z; z <= hi.Z; z++ {
			for y := lo.Y; y <= hi.Y; y++ {
				for x := lo.X; x <= hi.X; x++ {
					pos := core.BlockPos{X: x, Y: y, Z: z}
					want, loaded := storage.GetBlockState(pos)
					if !loaded {
						want = missing
					}
					if got[i] != want {
						t.Fatalf("box %v to %v: %v is %d, want %d", lo, hi, pos, got[i], want)
					}
					i++
				}
			}
		}
	}
}
