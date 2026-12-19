package engine

import (
	"cmp"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// findBlocksBySort is the scan findBlocksWithin replaced (every match by Get, stably sorted, then cut), which it
// must match block for block.
func findBlocksBySort(w *world.World, origin core.Vec3, maxDistance float64, states world.BlockStates, count uint64) []foundBlock {
	var found []foundBlock
	if states.IsEmpty() {
		return found
	}
	minY := w.MinY()
	radius := math.Max(maxDistance, 0)
	for chunkX := floorI32((origin.X - radius) / 16); chunkX <= floorI32((origin.X+radius)/16); chunkX++ {
		for chunkZ := floorI32((origin.Z - radius) / 16); chunkZ <= floorI32((origin.Z+radius)/16); chunkZ++ {
			shared := w.Chunks.Get(core.ChunkPos{X: chunkX, Z: chunkZ})
			if shared == nil {
				continue
			}
			shared.Read(func(chunk *world.Chunk) {
				for sectionIndex := range chunk.Sections {
					section := &chunk.Sections[sectionIndex]
					sectionLow := minY + int32(sectionIndex)*16
					if sectionLow+15 < floorI32(origin.Y-radius) || sectionLow > saturatingI32(math.Ceil(origin.Y+radius)) {
						continue
					}
					for index := range 4096 {
						if !states.Contains(section.States.Get(index)) {
							continue
						}
						x, y, z := section.States.PosFromIndex(index)
						pos := core.BlockPos{X: chunkX*16 + int32(x), Y: sectionLow + int32(y), Z: chunkZ*16 + int32(z)}
						if distance := pos.Center().DistanceTo(origin); distance <= radius {
							found = append(found, foundBlock{distance, pos})
						}
					}
				}
			})
		}
	}
	slices.SortStableFunc(found, func(a, b foundBlock) int { return cmp.Compare(a.distance, b.distance) })
	if uint64(len(found)) > count {
		found = found[:count]
	}
	return found
}

func findBlocksWorld(t testing.TB, random *rand.Rand) *world.World {
	t.Helper()
	partial := world.NewPartialChunkStorage(8)
	storage := world.NewDefaultChunkStorage()
	for x := int32(-2); x <= 2; x++ {
		for z := int32(-2); z <= 2; z++ {
			partial.Set(core.ChunkPos{X: x, Z: z}, world.NewChunk(), storage)
		}
	}
	t.Cleanup(func() { _ = partial })
	common := []block.State{block.Default(registry.BlockKindStone), block.Default(registry.BlockKindDirt),
		block.Default(registry.BlockKindOakLog), block.Default(registry.BlockKindIronOre)}
	for range 6000 {
		pos := core.BlockPos{X: random.Int32N(80) - 40, Y: random.Int32N(60) + 40, Z: random.Int32N(80) - 40}
		storage.SetBlockState(pos, common[random.IntN(len(common))])
	}
	// one section dense and varied enough for the global palette, one filled wholly with stone
	for index := range int32(4096) {
		pos := core.BlockPos{X: index & 15, Y: 80 + index>>8, Z: index >> 4 & 15}
		storage.SetBlockState(pos, block.State(1+random.IntN(900)))
	}
	for index := range int32(4096) {
		storage.SetBlockState(core.BlockPos{X: 16 + index&15, Y: 48 + index>>8, Z: index >> 4 & 15}, common[0])
	}
	return world.NewWorldWithChunks(world.NewWorldName("minecraft:overworld"), storage, nil)
}

func TestFindBlocksWithinMatchesAStableSortOfEveryMatch(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 5))
	w := findBlocksWorld(t, random)
	kinds := [][]registry.BlockKind{{registry.BlockKindStone}, {registry.BlockKindOakLog, registry.BlockKindIronOre},
		{registry.BlockKindAir}, {registry.BlockKindDiamondOre}, {registry.BlockKindStone, registry.BlockKindAir}}
	compared := 0
	for trial := range 400 {
		states := world.BlockKindStates(kinds[random.IntN(len(kinds))]...)
		origin := core.Vec3{X: random.Float64()*90 - 45, Y: random.Float64()*80 + 30, Z: random.Float64()*90 - 45}
		if trial%5 == 0 {
			origin = core.Vec3{X: float64(random.IntN(20)) + 0.5, Y: 70.5, Z: float64(random.IntN(20)) + 0.5}
		}
		maxDistance := []float64{0, 1, 4, 6, 16, 32, 48, -3}[random.IntN(8)]
		count := []uint64{0, 1, 4, 8, 24, 256, 257, 5000}[random.IntN(8)]
		got := findBlocksWithin(w, origin, maxDistance, states, count)
		want := findBlocksBySort(w, origin, maxDistance, states, count)
		if len(want) > 0 {
			compared++
		}
		if !slices.Equal(got, want) {
			t.Fatalf("trial %d (origin %v, distance %v, count %d): got %d blocks, want %d; first difference at %d",
				trial, origin, maxDistance, count, len(got), len(want), firstDifferentBlock(got, want))
		}
	}
	if compared < 150 {
		t.Fatalf("only %d trials found blocks", compared)
	}
}

func firstDifferentBlock(a, b []foundBlock) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

func BenchmarkFindBlocksWithin(b *testing.B) {
	w := findBlocksWorld(b, rand.New(rand.NewPCG(3, 5)))
	states := world.BlockKindStates(registry.BlockKindStone)
	origin := core.Vec3{X: 3.5, Y: 70, Z: 2.5}
	b.Run("sort", func(b *testing.B) {
		for b.Loop() {
			findBlocksBySort(w, origin, 32, states, 8)
		}
	})
	b.Run("nearest", func(b *testing.B) {
		for b.Loop() {
			findBlocksWithin(w, origin, 32, states, 8)
		}
	})
}
