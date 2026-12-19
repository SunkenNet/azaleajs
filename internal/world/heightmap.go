package world

import (
	"iter"
	"slices"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

type Heightmap struct {
	Data BitStorage
	MinY int32
	Kind core.HeightmapKind
}

// leaves is the minecraft:leaves block tag of 26.3. The generated block
// package has no tags (the data reports do not list them), so this is
// hand-ported from azalea-registry's tags::blocks::LEAVES.
var leaves = [...]registry.BlockKind{
	registry.BlockKindOakLeaves,
	registry.BlockKindSpruceLeaves,
	registry.BlockKindBirchLeaves,
	registry.BlockKindJungleLeaves,
	registry.BlockKindAcaciaLeaves,
	registry.BlockKindCherryLeaves,
	registry.BlockKindDarkOakLeaves,
	registry.BlockKindPaleOakLeaves,
	registry.BlockKindMangroveLeaves,
	registry.BlockKindRedPoplarLeaves,
	registry.BlockKindOrangePoplarLeaves,
	registry.BlockKindYellowPoplarLeaves,
	registry.BlockKindAzaleaLeaves,
	registry.BlockKindFloweringAzaleaLeaves,
}

// blocksMotion and motionBlocking keep azalea's approximations (its TODOs):
// any non-air block blocks motion, and so does a waterlogged one.
func blocksMotion(state block.State) bool { return !state.IsAir() }

func motionBlocking(state block.State) bool {
	if !state.IsAir() {
		return true
	}
	waterlogged, _ := state.Bool(block.PropWaterlogged)
	return waterlogged
}

func IsHeightmapOpaque(kind core.HeightmapKind, state block.State) bool {
	switch kind {
	case core.WorldSurfaceWg, core.WorldSurface:
		return !state.IsAir()
	case core.OceanFloorWg, core.OceanFloor:
		return blocksMotion(state)
	case core.MotionBlocking:
		return motionBlocking(state)
	case core.MotionBlockingNoLeaves:
		return motionBlocking(state) && !slices.Contains(leaves[:], state.Block())
	}
	return false
}

// NewHeightmap takes data as the server sent it. Data of the wrong length is
// ignored, leaving every column at MinY, and ok is false.
func NewHeightmap(kind core.HeightmapKind, dimensionHeight uint32, minY int32, data []uint64) (h Heightmap, ok bool) {
	bits := int(core.CeilLog2(dimensionHeight + 1))
	storage, _ := NewBitStorage(bits, 16*16, nil)
	ok = len(storage.data) == len(data)
	if ok {
		copy(storage.data, data)
	}
	return Heightmap{Data: storage, MinY: minY, Kind: kind}, ok
}

func HeightmapIndex(x, z uint8) int { return int(x) + int(z)*16 }

func (h *Heightmap) FirstAvailableAtIndex(index int) int32 {
	return int32(h.Data.Get(index)) + h.MinY
}

func (h *Heightmap) FirstAvailable(x, z uint8) int32 {
	return h.FirstAvailableAtIndex(HeightmapIndex(x, z))
}

func (h *Heightmap) HighestTaken(x, z uint8) int32 { return h.FirstAvailable(x, z) - 1 }

func (h *Heightmap) SetHeight(x, z uint8, height int32) {
	h.Data.Set(HeightmapIndex(x, z), uint64(height-h.MinY))
}

func (h *Heightmap) Update(pos core.ChunkBlockPos, state block.State, sections []Section) bool {
	firstAvailable := h.FirstAvailable(pos.X, pos.Z)
	if pos.Y <= firstAvailable-2 {
		return false
	}
	if IsHeightmapOpaque(h.Kind, state) {
		if pos.Y >= firstAvailable {
			h.SetHeight(pos.X, pos.Z, pos.Y+1)
			return true
		}
	} else if firstAvailable-1 == pos.Y {
		for y := pos.Y - 1; y >= h.MinY; y-- {
			below, _ := blockStateFromSections(sections, core.ChunkBlockPos{X: pos.X, Y: y, Z: pos.Z}, h.MinY)
			if IsHeightmapOpaque(h.Kind, below) {
				h.SetHeight(pos.X, pos.Z, y+1)
				return true
			}
		}
		h.SetHeight(pos.X, pos.Z, h.MinY)
		return true
	}
	return false
}

func (h *Heightmap) FirstAvailableAll() iter.Seq[core.ChunkBlockPos] {
	return h.positions(0)
}

func (h *Heightmap) HighestTakenAll() iter.Seq[core.ChunkBlockPos] {
	return h.positions(-1)
}

func (h *Heightmap) positions(offset int32) iter.Seq[core.ChunkBlockPos] {
	return func(yield func(core.ChunkBlockPos) bool) {
		for index, height := range h.Data.All() {
			pos := core.ChunkBlockPos{X: uint8(index % 16), Y: int32(height) + h.MinY + offset, Z: uint8(index / 16)}
			if !yield(pos) {
				return
			}
		}
	}
}

func (h Heightmap) Clone() Heightmap {
	h.Data = h.Data.Clone()
	return h
}
