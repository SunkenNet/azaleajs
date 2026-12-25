package mesh

import (
	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry/data"
	"azaleajs/internal/world"
)

const (
	localSide   = 18
	localVolume = localSide * localSide * localSide
)

// A block is absent where its chunk is not loaded or its section is outside the world; the mesher treats that as air,
// except that water draws no face against it.
type LocalSection struct {
	blocks  [localVolume]block.State
	present [localVolume]bool
	biomes  [16][16][16]data.Biome
	Pos     core.ChunkSectionPos
}

func localIndex(x, y, z int) int { return (x*localSide+y)*localSide + z }

func NewLocalSection(spos core.ChunkSectionPos) *LocalSection {
	return &LocalSection{Pos: spos}
}

func (s *LocalSection) Block(x, y, z int) (block.State, bool) {
	i := localIndex(x, y, z)
	return s.blocks[i], s.present[i]
}

func (s *LocalSection) SetBlock(x, y, z int, state block.State) {
	i := localIndex(x, y, z)
	s.blocks[i] = state
	s.present[i] = true
}

func (s *LocalSection) Biome(x, y, z int) data.Biome { return s.biomes[x][y][z] }

func (s *LocalSection) SetBiome(x, y, z int, biome data.Biome) { s.biomes[x][y][z] = biome }

func BuildLocalSection(w *world.World, spos core.ChunkSectionPos) (*LocalSection, bool) {
	center := w.Chunks.Get(core.ChunkPos{X: spos.X, Z: spos.Z})
	if center == nil {
		return nil, false
	}
	local := NewLocalSection(spos)
	baseY := int(spos.Y - w.Chunks.MinY()/16)

	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			column := center
			if dx != 0 || dz != 0 {
				column = w.Chunks.Get(core.ChunkPos{X: spos.X + dx, Z: spos.Z + dz})
				if column == nil {
					continue
				}
			}
			column.Read(func(chunk *world.Chunk) {
				local.copyColumn(chunk, baseY, int(dx), int(dz))
				if dx == 0 && dz == 0 && baseY >= 0 && baseY < len(chunk.Sections) {
					section := &chunk.Sections[baseY]
					for x := range 16 {
						for y := range 16 {
							for z := range 16 {
								local.biomes[x][y][z] = section.GetBiome(core.ChunkSectionBlockPos{X: uint8(x), Y: uint8(y), Z: uint8(z)})
							}
						}
					}
				}
			})
		}
	}
	return local, true
}

func span(offset int) (from, to, first int) {
	switch offset {
	case -1:
		return -1, -1, 15
	case 1:
		return 16, 16, 0
	}
	return 0, 15, 0
}

func (s *LocalSection) copyColumn(chunk *world.Chunk, baseY, dx, dz int) {
	x0, x1, sx0 := span(dx)
	z0, z1, sz0 := span(dz)
	for dy := -1; dy <= 1; dy++ {
		index := baseY + dy
		if index < 0 || index >= len(chunk.Sections) {
			continue
		}
		section := &chunk.Sections[index]
		y0, y1, sy0 := span(dy)
		for lx := x0; lx <= x1; lx++ {
			sx := uint8(sx0 + lx - x0)
			for ly := y0; ly <= y1; ly++ {
				sy := uint8(sy0 + ly - y0)
				for lz := z0; lz <= z1; lz++ {
					sz := uint8(sz0 + lz - z0)
					s.SetBlock(lx+1, ly+1, lz+1, section.GetBlockState(core.ChunkSectionBlockPos{X: sx, Y: sy, Z: sz}))
				}
			}
		}
	}
}
