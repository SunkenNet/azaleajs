package world

import (
	"math/rand/v2"
	"sync/atomic"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

func BenchmarkChunkSet(b *testing.B) {
	bedrock := block.Default(registry.BlockKindBedrock)
	for b.Loop() {
		chunk := NewChunk()
		for x := range uint8(16) {
			for z := range uint8(16) {
				chunk.SetBlockState(core.ChunkBlockPos{X: x, Y: 1, Z: z}, bedrock, 0)
			}
		}
	}
}

func filledStorage(b *testing.B, radius int32) *ChunkStorage {
	b.Helper()
	storage := NewDefaultChunkStorage()
	partial := NewPartialChunkStorage(uint32(radius))
	rng := rand.New(rand.NewPCG(1, 2))
	for x := -radius; x <= radius; x++ {
		for z := -radius; z <= radius; z++ {
			chunk := NewChunk()
			for i := range chunk.Sections[:8] {
				for j := range 4096 {
					chunk.Sections[i].States.Set(j, block.State(rng.IntN(40)))
				}
			}
			partial.Set(core.ChunkPos{X: x, Z: z}, chunk, storage)
		}
	}
	return storage
}

func benchPositions(n int, radius int32) []core.BlockPos {
	rng := rand.New(rand.NewPCG(3, 4))
	out := make([]core.BlockPos, n)
	span := int(radius*2+1) * 16
	for i := range out {
		out[i] = core.BlockPos{
			X: int32(rng.IntN(span)) - radius*16,
			Y: int32(rng.IntN(384)) - 64,
			Z: int32(rng.IntN(span)) - radius*16,
		}
	}
	return out
}

func BenchmarkChunkStorageGetBlockState(b *testing.B) {
	storage := NewDefaultChunkStorage()
	c := storage.Upsert(core.ChunkPos{}, NewChunk())
	defer storage.Release(c)
	for b.Loop() {
		for x := range int32(16) {
			for z := range int32(16) {
				for y := range int32(16) {
					storage.GetBlockState(core.BlockPos{X: x, Y: y, Z: z})
				}
			}
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*4096), "ns/lookup")
}

func BenchmarkGetBlockStateRandom(b *testing.B) {
	storage := filledStorage(b, 4)
	positions := benchPositions(1<<16, 4)
	i := 0
	for b.Loop() {
		storage.GetBlockState(positions[i&(len(positions)-1)])
		i++
	}
}

func BenchmarkGetBlockStateParallel(b *testing.B) {
	storage := filledStorage(b, 4)
	positions := benchPositions(1<<16, 4)
	var seed atomic.Int64
	b.RunParallel(func(pb *testing.PB) {
		i := int(seed.Add(7919))
		for pb.Next() {
			storage.GetBlockState(positions[i&(len(positions)-1)])
			i++
		}
	})
}

func BenchmarkGetBlockStateParallelWithWriter(b *testing.B) {
	storage := filledStorage(b, 4)
	positions := benchPositions(1<<16, 4)
	stop := make(chan struct{})
	done := make(chan struct{})
	stone := block.Default(registry.BlockKindStone)
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			storage.SetBlockState(positions[(i*31)&(len(positions)-1)], stone)
		}
	}()
	var seed atomic.Int64
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := int(seed.Add(7919))
		for pb.Next() {
			storage.GetBlockState(positions[i&(len(positions)-1)])
			i++
		}
	})
	b.StopTimer()
	close(stop)
	<-done
}

func BenchmarkSectionScan(b *testing.B) {
	storage := filledStorage(b, 0)
	c := storage.Get(core.ChunkPos{})
	var sink block.State
	for b.Loop() {
		c.Read(func(chunk *Chunk) {
			s := &chunk.Sections[0]
			for i := range 4096 {
				sink ^= s.States.Get(i)
			}
		})
	}
	_ = sink
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*4096), "ns/block")
}

func BenchmarkSetBlockState(b *testing.B) {
	storage := filledStorage(b, 4)
	positions := benchPositions(1<<16, 4)
	i := 0
	for b.Loop() {
		storage.SetBlockState(positions[i&(len(positions)-1)], block.State(i%40))
		i++
	}
}

func benchBitStorageSet(b *testing.B, bits int) {
	storage, _ := NewBitStorage(bits, 4096, nil)
	rng := rand.New(rand.NewPCG(5, 6))
	indices := make([]int, 4096)
	for i := range indices {
		indices[i] = rng.IntN(4096)
	}
	for b.Loop() {
		for _, index := range indices {
			storage.Set(index, 1)
		}
	}
}

func BenchmarkBitStorageSet1(b *testing.B) { benchBitStorageSet(b, 1) }
func BenchmarkBitStorageSet2(b *testing.B) { benchBitStorageSet(b, 2) }
func BenchmarkBitStorageSet3(b *testing.B) { benchBitStorageSet(b, 3) }

func BenchmarkReadVanillaChunk(b *testing.B) {
	fx, payload := readChunkFixture(b)
	biomes := BiomeStrategy(fx.BiomeCount)
	for b.Loop() {
		r := buf.NewReader(payload)
		d := ReadChunkData(r)
		if _, err := ReadChunkFromData(d, fx.Height, fx.MinY, biomes); err != nil {
			b.Fatal(err)
		}
	}
}
