package mesh

import (
	"slices"
	"sync"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

type BlockVertex struct {
	Position [3]float32
	AO       float32
	UV       [2]float32
	Tint     [3]float32
}

type MeshData struct {
	Vertices []BlockVertex
	Indices  []uint32
	Section  core.ChunkSectionPos
}

type MeshResult struct{ Blocks, Water MeshData }

const flagPresent stateFlags = 1 << 7

type meshBuilder struct {
	section *LocalSection
	flags   [localVolume]stateFlags
	table   *bakedTable
	atlasW  uint32
	atlasH  uint32
	colors  colorContext

	blockVertices []BlockVertex
	blockIndices  []uint32
	waterVertices []BlockVertex
	waterIndices  []uint32
}

func appendQuad(vertices []BlockVertex, indices []uint32, quad *[4]BlockVertex) ([]BlockVertex, []uint32) {
	start := uint32(len(vertices))
	vertices = append(vertices, quad[:]...)
	indices = append(indices, start, start+1, start+2, start, start+2, start+3)
	return vertices, indices
}

func (b *meshBuilder) flagsAt(x, y, z int) stateFlags {
	if x < 0 || y < 0 || z < 0 || x >= localSide || y >= localSide || z >= localSide {
		return 0
	}
	return b.flags[localIndex(x, y, z)]
}

func MeshSection(section *LocalSection, biomes []BiomeElement, a *BlockAssets) MeshResult {
	// The builder and its growing buffers are reused across sections; the result is copied out at its exact size.
	b := builderPool.Get().(*meshBuilder)
	defer b.release()
	b.section = section
	b.table = a.bakedModels()
	b.atlasW, b.atlasH = a.Atlas.Width, a.Atlas.Height
	b.colors = colorContext{section: section, biomes: biomes, assets: a}
	global := flagsTable()
	for i, present := range section.present {
		b.flags[i] = 0
		if present {
			b.flags[i] = flagsOf(global, section.blocks[i]) | flagPresent
		}
	}

	for y := 1; y <= 16; y++ {
		for x := 1; x <= 16; x++ {
			for z := 1; z <= 16; z++ {
				i := localIndex(x, y, z)
				f := b.flags[i]
				if f&flagPresent == 0 || f&flagAir != 0 {
					continue
				}
				state := section.blocks[i]
				if f&flagWater != 0 {
					b.meshWater(state, x, y, z)
				}
				b.meshBlock(state, x, y, z)
			}
		}
	}

	return MeshResult{
		Blocks: MeshData{Vertices: slices.Clone(b.blockVertices), Indices: slices.Clone(b.blockIndices), Section: section.Pos},
		Water:  MeshData{Vertices: slices.Clone(b.waterVertices), Indices: slices.Clone(b.waterIndices), Section: section.Pos},
	}
}

var builderPool = sync.Pool{New: func() any { return &meshBuilder{} }}

func (b *meshBuilder) release() {
	b.section, b.table, b.colors = nil, nil, colorContext{}
	b.blockVertices, b.blockIndices = b.blockVertices[:0], b.blockIndices[:0]
	b.waterVertices, b.waterIndices = b.waterVertices[:0], b.waterIndices[:0]
	builderPool.Put(b)
}

func (b *meshBuilder) worldBase(x, y, z int) [3]float32 {
	spos := b.section.Pos
	return [3]float32{
		float32(x-1) + float32(spos.X)*16,
		float32(y-1) + float32(spos.Y)*16,
		float32(z-1) + float32(spos.Z)*16,
	}
}

func (b *meshBuilder) faceOccluded(x, y, z int, dir direction) bool {
	n := dirNormals[dir]
	nx, ny, nz := x+n[0], y+n[1], z+n[2]
	if nx < 0 || ny < 0 || nz < 0 || nx >= localSide || ny >= localSide || nz >= localSide {
		return true
	}
	return b.flags[localIndex(nx, ny, nz)]&flagOccludes != 0
}

func (b *meshBuilder) solid(x, y, z int) bool {
	return b.flagsAt(x, y, z)&flagCollisionFull != 0
}

func vertexAO(side1, side2, corner bool) float32 {
	if side1 && side2 {
		return 0
	}
	occluders := 0
	if side1 || side2 {
		occluders++
	}
	if corner {
		occluders++
	}
	return float32(3 - occluders)
}

func (b *meshBuilder) computeAO(x, y, z int, offset [3]int, dir direction) float32 {
	ox, oy, oz := offset[0]*2-1, offset[1]*2-1, offset[2]*2-1
	corner := b.solid(x+ox, y+oy, z+oz)
	switch dir {
	case dirEast, dirWest:
		return vertexAO(b.solid(x+ox, y, z+oz), b.solid(x+ox, y+oy, z), corner)
	case dirUp, dirDown:
		return vertexAO(b.solid(x, y+oy, z+oz), b.solid(x+ox, y+oy, z), corner)
	}
	return vertexAO(b.solid(x, y+oy, z+oz), b.solid(x+ox, y, z+oz), corner)
}

type tintCache struct {
	state    block.State
	provider tintProvider
	have     [2]bool
	values   [2][3]float32
}

func (b *meshBuilder) tint(cache *tintCache, x, y, z int, tintIndex int32) [3]float32 {
	slot := 1
	if tintIndex == -1 {
		slot = 0
	}
	if !cache.have[slot] {
		cache.values[slot] = b.colors.color(cache.state, cache.provider, x, y, z, tintIndex)
		cache.have[slot] = true
	}
	return cache.values[slot]
}

func (b *meshBuilder) meshBlock(state block.State, x, y, z int) {
	if int(state) >= len(b.table.states) {
		return
	}
	models := b.table.states[state]
	if len(models) == 0 {
		return
	}
	cache := tintCache{state: state, provider: providerOf(state.Block())}
	base := b.worldBase(x, y, z)
	var quad [4]BlockVertex
	for _, model := range models {
		for q := range model.quads {
			baked := &model.quads[q]
			if baked.cull != noCull && b.faceOccluded(x, y, z, direction(baked.cull)) {
				continue
			}
			tint := b.tint(&cache, x, y, z, baked.tintIndex)
			for i := range 4 {
				ao := float32(3)
				if model.ambientOcclusion {
					ao = b.computeAO(x, y, z, faceOffsets[baked.dir][i], baked.dir)
				}
				corner := baked.corners[i]
				quad[i] = BlockVertex{
					Position: [3]float32{corner[0] + base[0], corner[1] + base[1], corner[2] + base[2]},
					AO:       ao,
					UV:       baked.uvs[i],
					Tint:     tint,
				}
			}
			b.blockVertices, b.blockIndices = appendQuad(b.blockVertices, b.blockIndices, &quad)
		}
	}
}

func (b *meshBuilder) fluidHeight(x, y, z int) float32 {
	i := localIndex(x, y, z)
	if b.flags[i]&flagWater == 0 {
		return 1
	}
	level := uint32(propertyInt(b.section.blocks[i], "level"))
	if level == 0 {
		return 1
	}
	// Rust computes (8 - level) in u32, which wraps for falling water (level 9..15) in release builds.
	return float32(8-level) / 8
}

func averageHeights(center, a, c float32) float32 {
	var sum, weight float32
	for _, h := range [3]float32{center, a, c} {
		if h >= 0.8 {
			sum += float32(h * 10)
			weight += 10
		} else if h >= 0 {
			sum += h
			weight++
		}
	}
	if weight > 0 {
		return sum / weight
	}
	return 0
}

func (b *meshBuilder) countsAsWater(f stateFlags) bool {
	return f&flagPresent == 0 || f&flagWater != 0
}

func (b *meshBuilder) meshWater(state block.State, x, y, z int) {
	if !b.table.hasWater {
		return
	}
	tint := b.colors.color(state, providerOf(registry.BlockKindWater), x, y, z, 0)

	center := b.fluidHeight(x, y, z)
	north := b.fluidHeight(x, y, z-1)
	south := b.fluidHeight(x, y, z+1)
	east := b.fluidHeight(x+1, y, z)
	west := b.fluidHeight(x-1, y, z)

	ne := averageHeights(center, north, east)
	nw := averageHeights(center, north, west)
	se := averageHeights(center, south, east)
	sw := averageHeights(center, south, west)

	base := b.worldBase(x, y, z)
	still := quadUVs(b.table.waterStill, b.atlasW, b.atlasH)

	if !b.countsAsWater(b.flags[localIndex(x, y+1, z)]) {
		positions := [4][3]float32{
			{base[0], base[1] + sw, base[2]},
			{base[0], base[1] + nw, base[2] + 1},
			{base[0] + 1, base[1] + ne, base[2] + 1},
			{base[0] + 1, base[1] + se, base[2]},
		}
		b.pushWater(&positions, &still, tint)
	}

	if !b.countsAsWater(b.flags[localIndex(x, y-1, z)]) {
		positions := [4][3]float32{
			{base[0], base[1], base[2]},
			{base[0] + 1, base[1], base[2]},
			{base[0] + 1, base[1], base[2] + 1},
			{base[0], base[1], base[2] + 1},
		}
		b.pushWater(&positions, &still, tint)
	}

	flow := quadUVs(b.table.waterFlow, b.atlasW, b.atlasH)
	for _, side := range waterSides {
		if b.countsAsWater(b.flags[localIndex(x+side.offset[0], y, z+side.offset[2])]) {
			continue
		}
		lowA := [3]float32{base[0] + side.lowA[0], base[1] + side.lowA[1], base[2] + side.lowA[2]}
		lowB := [3]float32{base[0] + side.lowB[0], base[1] + side.lowB[1], base[2] + side.lowB[2]}
		positions := [4][3]float32{
			lowA,
			{lowA[0], lowA[1] + center, lowA[2]},
			{lowB[0], lowB[1] + center, lowB[2]},
			lowB,
		}
		b.pushWater(&positions, &flow, tint)
	}
}

type waterSide struct {
	offset     [3]int
	lowA, lowB [3]float32
}

var waterSides = [4]waterSide{
	{[3]int{0, 0, -1}, [3]float32{0, 0, 0}, [3]float32{1, 0, 0}},
	{[3]int{0, 0, 1}, [3]float32{0, 0, 1}, [3]float32{1, 0, 1}},
	{[3]int{-1, 0, 0}, [3]float32{0, 0, 0}, [3]float32{0, 0, 1}},
	{[3]int{1, 0, 0}, [3]float32{1, 0, 0}, [3]float32{1, 0, 1}},
}

func (b *meshBuilder) pushWater(positions *[4][3]float32, uvs *[4][2]float32, tint [3]float32) {
	var quad [4]BlockVertex
	for i := range 4 {
		quad[i] = BlockVertex{Position: positions[i], AO: 3, UV: uvs[i], Tint: tint}
	}
	b.waterVertices, b.waterIndices = appendQuad(b.waterVertices, b.waterIndices, &quad)
}
