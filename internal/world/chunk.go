package world

import (
	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/registry/data"
)

// Chunk is a 16 block wide column of sections. It does not know its min_y;
// the ChunkStorage holding it does.
type Chunk struct {
	Sections      []Section
	Heightmaps    []Heightmap
	BlockEntities []BlockEntity
}

func NewChunk() Chunk { return NewChunkWithSections(384 / SectionHeight) }

func NewChunkWithSections(count int) Chunk {
	sections := make([]Section, count)
	for i := range sections {
		sections[i] = NewSection()
	}
	return Chunk{Sections: sections}
}

func CalculateChunkStorageRange(viewDistance uint32) uint32 {
	return max(viewDistance, 2) + 3
}

// ReadChunk reads dimensionHeight/16 sections from a chunk packet's buffer and
// takes the packet's heightmaps. Heightmaps of the wrong length are kept
// empty, as azalea does.
func ReadChunk(r *buf.Reader, dimensionHeight uint32, minY int32, heightmaps []HeightmapData, biomes Strategy) Chunk {
	count := int(dimensionHeight / SectionHeight)
	sections := make([]Section, count)
	for i := range sections {
		sections[i] = ReadSection(r, biomes)
		if r.Err() != nil {
			return Chunk{}
		}
	}
	chunk := Chunk{Sections: sections}
	for _, hm := range heightmaps {
		h, _ := NewHeightmap(hm.Kind, dimensionHeight, minY, hm.Data)
		chunk.setHeightmap(h)
	}
	return chunk
}

func (c *Chunk) setHeightmap(h Heightmap) {
	for i := range c.Heightmaps {
		if c.Heightmaps[i].Kind == h.Kind {
			c.Heightmaps[i] = h
			return
		}
	}
	c.Heightmaps = append(c.Heightmaps, h)
}

func (c *Chunk) Heightmap(kind core.HeightmapKind) (*Heightmap, bool) {
	for i := range c.Heightmaps {
		if c.Heightmaps[i].Kind == kind {
			return &c.Heightmaps[i], true
		}
	}
	return nil, false
}

func blockStateFromSections(sections []Section, pos core.ChunkBlockPos, minY int32) (block.State, bool) {
	if pos.Y < minY {
		return 0, false
	}
	index := SectionIndex(pos.Y, minY)
	if index >= uint32(len(sections)) {
		return 0, false
	}
	return sections[index].States.Get(int(pos.Y&15)<<8 | int(pos.Z&15)<<4 | int(pos.X&15)), true
}

func (c *Chunk) GetBlockState(pos core.ChunkBlockPos, minY int32) (block.State, bool) {
	return blockStateFromSections(c.Sections, pos, minY)
}

func (c *Chunk) GetAndSetBlockState(pos core.ChunkBlockPos, state block.State, minY int32) block.State {
	index := SectionIndex(pos.Y, minY)
	if index >= uint32(len(c.Sections)) {
		return 0
	}
	previous := c.Sections[index].GetAndSetBlockState(pos.ChunkSectionBlockPos(), state)
	for i := range c.Heightmaps {
		c.Heightmaps[i].Update(pos, state, c.Sections)
	}
	return previous
}

func (c *Chunk) SetBlockState(pos core.ChunkBlockPos, state block.State, minY int32) {
	c.GetAndSetBlockState(pos, state, minY)
}

// GetBiome takes pos.Y in biome cells (block y >> 2), as core.ChunkBiomePos
// has it. azalea finds the section from that y as if it were a block y, which
// picks the wrong section; this finds it from the block y.
func (c *Chunk) GetBiome(pos core.ChunkBiomePos, minY int32) (data.Biome, bool) {
	blockY := pos.Y << 2
	if blockY < minY {
		return 0, false
	}
	index := SectionIndex(blockY, minY)
	if index >= uint32(len(c.Sections)) {
		return 0, false
	}
	return c.Sections[index].GetBiome(pos.ChunkSectionBiomePos()), true
}

func (c Chunk) Clone() Chunk {
	sections := make([]Section, len(c.Sections))
	for i, s := range c.Sections {
		sections[i] = s.Clone()
	}
	heightmaps := make([]Heightmap, len(c.Heightmaps))
	for i, h := range c.Heightmaps {
		heightmaps[i] = h.Clone()
	}
	c.Sections = sections
	c.Heightmaps = heightmaps
	c.BlockEntities = append([]BlockEntity(nil), c.BlockEntities...)
	return c
}
