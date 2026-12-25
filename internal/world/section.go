package world

import (
	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/registry/data"
)

const SectionHeight = 16

// Section is 16x16x16 blocks. BlockCount starts as the server's count of
// non-air blocks and follows block changes; FluidCount stays as the server
// sent it, as in azalea.
type Section struct {
	BlockCount uint16
	FluidCount uint16
	States     PalettedContainer[block.State]
	Biomes     PalettedContainer[data.Biome]
}

func NewSection() Section {
	return Section{
		States: NewPalettedContainer[block.State](BlockStateStrategy),
		Biomes: NewPalettedContainer[data.Biome](BiomeStrategy(0)),
	}
}

func ReadSection(r *buf.Reader, biomes Strategy) Section {
	var s Section
	s.BlockCount = r.U16()
	s.FluidCount = r.U16()
	s.States = ReadPalettedContainer[block.State](r, BlockStateStrategy)
	s.Biomes = ReadPalettedContainer[data.Biome](r, biomes)
	return s
}

func (s *Section) Write(w *buf.Writer) {
	w.U16(s.BlockCount)
	w.U16(s.FluidCount)
	s.States.Write(w)
	s.Biomes.Write(w)
}

func blockIndex(pos core.ChunkSectionBlockPos) int {
	return (int(pos.Y&15)<<4|int(pos.Z&15))<<4 | int(pos.X&15)
}

func (s *Section) GetBlockState(pos core.ChunkSectionBlockPos) block.State {
	return s.States.Get(blockIndex(pos))
}

func (s *Section) GetAndSetBlockState(pos core.ChunkSectionBlockPos, state block.State) block.State {
	previous := s.States.GetAndSet(blockIndex(pos), state)
	switch wasAir, isAir := previous.IsAir(), state.IsAir(); {
	case wasAir && !isAir:
		s.BlockCount++
	case !wasAir && isAir && s.BlockCount > 0:
		s.BlockCount--
	}
	return previous
}

// GetBiome is the biome of one block.
func (s *Section) GetBiome(pos core.ChunkSectionBlockPos) data.Biome {
	return s.Biomes.Get(blockIndex(pos))
}

func (s *Section) SetBiome(pos core.ChunkSectionBlockPos, biome data.Biome) {
	s.Biomes.Set(blockIndex(pos), biome)
}

func (s *Section) GetAndSetBiome(pos core.ChunkSectionBlockPos, biome data.Biome) data.Biome {
	return s.Biomes.GetAndSet(blockIndex(pos), biome)
}

func (s Section) Clone() Section {
	s.States = s.States.Clone()
	s.Biomes = s.Biomes.Clone()
	return s
}

func SectionIndex(y, minY int32) uint32 {
	return uint32((y >> 4) - (minY >> 4))
}
