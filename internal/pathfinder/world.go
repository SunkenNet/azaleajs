package pathfinder

import (
	"math"
	"sync"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// What the pathfinder needs to know about a block state, precomputed for
// every state.
const (
	classPassable uint8 = 1 << iota
	classSolid
	classStandable
	classWater
	classLiquid
	classFalling
)

var stateClasses = sync.OnceValue(func() *[block.StateCount]uint8 {
	var classes [block.StateCount]uint8
	falling := map[block.State]bool{}
	for _, kind := range fallingBlockKinds {
		falling[block.Default(kind)] = true
	}
	for i := range classes {
		s := block.State(i)
		var c uint8
		if IsBlockStatePassable(s) {
			c |= classPassable
		}
		if IsBlockStateSolid(s) {
			c |= classSolid
		}
		if IsBlockStateStandable(s) {
			c |= classStandable
		}
		if IsBlockStateWater(s) {
			c |= classWater
		}
		if kind := s.Block(); kind == registry.BlockKindWater || kind == registry.BlockKindLava || IsWaterlogged(s) {
			c |= classLiquid
		}
		if falling[s] {
			c |= classFalling
		}
		classes[i] = c
	}
	return &classes
})

func classOf(s block.State) uint8 {
	if s >= block.StateCount {
		return 0
	}
	return stateClasses()[s]
}

// fallingBlockKinds are the blocks whose default states MiningCache treats
// as falling: breaking the block under one costs breaking it too.
var fallingBlockKinds = []registry.BlockKind{
	registry.BlockKindSand, registry.BlockKindRedSand, registry.BlockKindGravel,
	registry.BlockKindAnvil, registry.BlockKindChippedAnvil, registry.BlockKindDamagedAnvil,
	registry.BlockKindWhiteConcretePowder, registry.BlockKindOrangeConcretePowder,
	registry.BlockKindMagentaConcretePowder, registry.BlockKindLightBlueConcretePowder,
	registry.BlockKindYellowConcretePowder, registry.BlockKindLimeConcretePowder,
	registry.BlockKindPinkConcretePowder, registry.BlockKindGrayConcretePowder,
	registry.BlockKindLightGrayConcretePowder, registry.BlockKindCyanConcretePowder,
	registry.BlockKindPurpleConcretePowder, registry.BlockKindBlueConcretePowder,
	registry.BlockKindBrownConcretePowder, registry.BlockKindGreenConcretePowder,
	registry.BlockKindRedConcretePowder, registry.BlockKindBlackConcretePowder,
}

// IsBlockStatePassable reports whether a bot can walk through the block.
func IsBlockStatePassable(s block.State) bool {
	if s.IsAir() {
		return true
	}
	if !s.IsCollisionEmpty() {
		return false
	}
	kind := s.Block()
	switch {
	case kind == registry.BlockKindWater, IsWaterlogged(s), kind == registry.BlockKindLava:
		return false
	// waterlogged misses seagrass and some other water blocks
	case s == block.Default(registry.BlockKindSeagrass):
		return false
	case kind == registry.BlockKindFire, kind == registry.BlockKindSoulFire:
		return false
	// a bot cannot jump out of powder snow
	case kind == registry.BlockKindPowderSnow:
		return false
	case kind == registry.BlockKindSweetBerryBush:
		return false
	}
	return true
}

// IsBlockStateSolid reports whether the block's top is solid enough to stand
// on and jump from.
func IsBlockStateSolid(s block.State) bool {
	if s.IsAir() {
		return false
	}
	if s.IsCollisionFull() {
		return s != block.Default(registry.BlockKindMagmaBlock)
	}
	if kind, ok := s.ValueName(block.PropSlabKind); ok && (kind == "top" || kind == "double") {
		return true
	}
	kind := s.Block()
	return kind == registry.BlockKindDirtPath || kind == registry.BlockKindFarmland
}

// IsBlockStateStandable reports whether a bot can stand on the block, though
// maybe not jump from it.
func IsBlockStateStandable(s block.State) bool {
	if s.IsAir() {
		return false
	}
	if IsBlockStateSolid(s) {
		return true
	}
	_, slab := s.Get(block.PropSlabKind)
	_, stair := s.Get(block.PropStairShape)
	return slab || stair
}

// IsBlockStateWater reports a water source block.
func IsBlockStateWater(s block.State) bool { return s == block.Default(registry.BlockKindWater) }

const sectionBlocks = 4096

// sectionBitsets is the packed classification of one chunk section's
// blocks, indexed as y<<8 | z<<4 | x.
type sectionBitsets struct {
	loaded    bool
	pos       SmallChunkSectionPos
	passable  [sectionBlocks / 64]uint64
	solid     [sectionBlocks / 64]uint64
	standable [sectionBlocks / 64]uint64
	water     [sectionBlocks / 64]uint64
}

func bitAt(set *[sectionBlocks / 64]uint64, i uint32) bool { return set[i>>6]&(1<<(i&63)) != 0 }

const fastSectionsSize = 16 * 16 * 16

func fastSectionIndex(p SmallChunkSectionPos) int {
	return int(uint32(p.Y)&15) + int(uint16(p.X)&15)*16 + int(uint16(p.Z)&15)*256
}

const maxViewDistance = 32

// chunkRef is a chunk in the world view's chunk cache. Sections are read
// from the live chunk under its lock when first needed, rather than copying
// the whole chunk on first use as azalea does; a static world reads the
// same either way.
// sectionStates is a section's block states; azalea's states are 16 bits too.
type sectionStates [sectionBlocks]uint16

type chunkRef struct {
	pos      core.ChunkPos
	chunk    *world.SharedChunk
	sections []*sectionStates
}

func (c *chunkRef) empty() bool { return c.chunk == nil }

type miningCostEntry struct {
	pos  uint64
	cost float32
	gen  uint32
}

// CachedWorld is the pathfinder's view of a world during one search:
// positions are relative to an origin, and each chunk section's blocks are
// classified into bitsets the first time they are looked at. It belongs to
// one goroutine; Release returns it for reuse.
type CachedWorld struct {
	origin core.BlockPos
	minY   int32
	world  *world.World

	bounded   [maxViewDistance * maxViewDistance]chunkRef
	unbounded map[core.ChunkPos]*chunkRef

	fast     [fastSectionsSize]*sectionBitsets
	fallback sectionTable

	freeBitsets []*sectionBitsets
	usedBitsets []*sectionBitsets
	freeStates  []*sectionStates
	usedStates  []*sectionStates

	miningCosts    []miningCostEntry
	miningCostBits uint
	miningCostGen  uint32
}

const maxPooledSections = 256

var cachedWorlds = [2]keptPool[CachedWorld]{
	{limit: 4, fresh: func() *CachedWorld { return &CachedWorld{miningCostBits: 6} }},
	{limit: 8, fresh: func() *CachedWorld { return &CachedWorld{miningCostBits: 4} }},
}

// NewCachedWorld is a view of w for a search from origin.
func NewCachedWorld(w *world.World, origin core.BlockPos) *CachedWorld {
	return newCachedWorld(w, origin, false)
}

// newCachedWorld takes a smaller mining cost cache for short checks. The
// cache only saves work, so its size cannot change a result.
func newCachedWorld(w *world.World, origin core.BlockPos, small bool) *CachedWorld {
	pool := 0
	if small {
		pool = 1
	}
	c := cachedWorlds[pool].get()
	c.origin = origin
	c.world = w
	c.minY = w.MinY()
	// a new generation empties the pooled mining cost cache without clearing it
	c.miningCostGen++
	if c.miningCostGen == 0 {
		clear(c.miningCosts)
		c.miningCostGen = 1
	}
	return c
}

// Release returns the view for reuse; it must not be used afterwards.
func (w *CachedWorld) Release() {
	for i := range w.bounded {
		w.bounded[i] = chunkRef{}
	}
	clear(w.unbounded)
	// most views touch a few sections, so only their slots are cleared rather than the whole array
	for _, b := range w.usedBitsets {
		if fi := fastSectionIndex(b.pos); w.fast[fi] == b {
			w.fast[fi] = nil
		}
	}
	w.fallback.reset()
	// a huge search does not keep its sections in the pool
	w.freeBitsets = append(w.freeBitsets, w.usedBitsets...)
	w.freeBitsets = trimPooled(w.freeBitsets)
	clear(w.usedBitsets)
	w.usedBitsets = w.usedBitsets[:0]
	w.freeStates = append(w.freeStates, w.usedStates...)
	w.freeStates = trimPooled(w.freeStates)
	clear(w.usedStates)
	w.usedStates = w.usedStates[:0]
	w.world = nil
	pool := 0
	if w.miningCostBits != 6 {
		pool = 1
	}
	cachedWorlds[pool].put(w)
}

func trimPooled[T any](free []*T) []*T {
	if len(free) > maxPooledSections {
		clear(free[maxPooledSections:])
		free = free[:maxPooledSections]
	}
	return free
}

func (w *CachedWorld) Origin() core.BlockPos { return w.origin }

func remEuclid(a, b int32) int32 {
	r := a % b
	if r < 0 {
		r += b
	}
	return r
}

// withSection finds a section's chunk, caching it, as azalea's with_section
// does. It keeps that function's quirk: when two chunks 32 apart share a
// slot of the bounded cache, the cache switches to a map and that one
// lookup misses, as if the chunk were not loaded.
func (w *CachedWorld) withSection(sp SmallChunkSectionPos) (*chunkRef, int) {
	if sp.Y*16 < w.minY {
		return nil, 0
	}
	cp := core.ChunkPos{X: int32(sp.X), Z: int32(sp.Z)}
	index := int(world.SectionIndex(sp.Y*16, w.minY))

	cacheIndex := 0
	if len(w.unbounded) == 0 {
		cacheIndex = int(remEuclid(cp.X, maxViewDistance)*maxViewDistance + remEuclid(cp.Z, maxViewDistance))
		ref := &w.bounded[cacheIndex]
		if !ref.empty() {
			if ref.pos != cp {
				if w.unbounded == nil {
					w.unbounded = map[core.ChunkPos]*chunkRef{}
				}
				for i := range w.bounded {
					moving := &w.bounded[i]
					if !moving.empty() {
						moved := *moving
						w.unbounded[moving.pos] = &moved
						moving.chunk, moving.sections = nil, nil
					}
				}
			}
			if index >= len(ref.sections) {
				return nil, 0
			}
			return ref, index
		}
	} else if ref, ok := w.unbounded[cp]; ok {
		if index >= len(ref.sections) {
			return nil, 0
		}
		return ref, index
	}

	chunk := w.world.Chunks.Get(cp)
	if chunk == nil {
		return nil, 0
	}
	count := 0
	chunk.Read(func(c *world.Chunk) { count = len(c.Sections) })
	if index >= count {
		return nil, 0
	}
	ref := chunkRef{pos: cp, chunk: chunk, sections: make([]*sectionStates, count)}
	if len(w.unbounded) == 0 {
		w.bounded[cacheIndex] = ref
		return &w.bounded[cacheIndex], index
	}
	stored := &ref
	w.unbounded[cp] = stored
	return stored, index
}

// states is the section's blocks, read from the chunk the first time.
func (w *CachedWorld) states(ref *chunkRef, index int) *sectionStates {
	if s := ref.sections[index]; s != nil {
		return s
	}
	var s *sectionStates
	if n := len(w.freeStates); n > 0 {
		s = w.freeStates[n-1]
		w.freeStates = w.freeStates[:n-1]
	} else {
		s = new(sectionStates)
	}
	w.usedStates = append(w.usedStates, s)
	ref.chunk.Read(func(c *world.Chunk) {
		if index >= len(c.Sections) {
			*s = sectionStates{}
			return
		}
		decodeStates(&c.Sections[index].States, s)
	})
	ref.sections[index] = s
	return s
}

func decodeStates(c *world.PalettedContainer[block.State], out *sectionStates) {
	if c.Kind() == world.SingleValue {
		v := uint16(c.Get(0))
		for i := range out {
			out[i] = v
		}
		return
	}
	ids := (*[sectionBlocks]uint16)(out)
	readPaletteIDs(c.Storage(), ids)
	if c.Kind() == world.Global {
		return
	}
	var palette [256]uint16
	for i, s := range c.Palette() {
		palette[i] = uint16(s)
	}
	for i, id := range ids {
		out[i] = palette[id&255]
	}
}

// readPaletteIDs unpacks a section's storage word by word, which is much
// faster than reading each index on its own.
func readPaletteIDs(s *world.BitStorage, out *[sectionBlocks]uint16) {
	data := s.Data()
	bits := s.Bits()
	if len(data) == 0 || bits == 0 {
		*out = [sectionBlocks]uint16{}
		return
	}
	perWord := 64 / bits
	mask := uint64(1)<<bits - 1
	i := 0
	for _, word := range data {
		for range perWord {
			if i == sectionBlocks {
				return
			}
			out[i] = uint16(word & mask)
			word >>= bits
			i++
		}
	}
}

func sectionBlockIndex(pos core.BlockPos) uint32 {
	return uint32(pos.Y&15)<<8 | uint32(pos.Z&15)<<4 | uint32(pos.X&15)
}

func (w *CachedWorld) newBitsets(sp SmallChunkSectionPos) *sectionBitsets {
	var b *sectionBitsets
	if n := len(w.freeBitsets); n > 0 {
		b = w.freeBitsets[n-1]
		w.freeBitsets = w.freeBitsets[:n-1]
		*b = sectionBitsets{}
	} else {
		b = new(sectionBitsets)
	}
	w.usedBitsets = append(w.usedBitsets, b)
	b.pos = sp
	ref, index := w.withSection(sp)
	if ref == nil {
		return b
	}
	classes := stateClasses()
	ref.chunk.Read(func(c *world.Chunk) {
		if index >= len(c.Sections) {
			return
		}
		b.loaded = true
		states := &c.Sections[index].States
		if states.Kind() == world.SingleValue {
			fillBitsets(b, classOf(states.Get(0)))
			return
		}
		var ids [sectionBlocks]uint16
		readPaletteIDs(states.Storage(), &ids)
		var paletteClasses [256]uint8
		if states.Kind() != world.Global {
			air := classOf(0)
			for i := range paletteClasses {
				paletteClasses[i] = air
			}
			for i, s := range states.Palette() {
				paletteClasses[i] = classOf(s)
			}
		}
		global := states.Kind() == world.Global
		for word := range sectionBlocks / 64 {
			var passable, solid, standable, water uint64
			for j, id := range ids[word*64 : word*64+64] {
				var class uint8
				if global {
					if int(id) < int(block.StateCount) {
						class = classes[id]
					}
				} else {
					class = paletteClasses[id&255]
				}
				bit := uint64(1) << j
				if class&classPassable != 0 {
					passable |= bit
				}
				if class&classSolid != 0 {
					solid |= bit
				}
				if class&classStandable != 0 {
					standable |= bit
				}
				if class&classWater != 0 {
					water |= bit
				}
			}
			b.passable[word], b.solid[word], b.standable[word], b.water[word] = passable, solid, standable, water
		}
	})
	return b
}

func fillBitsets(b *sectionBitsets, class uint8) {
	fill := func(set *[sectionBlocks / 64]uint64, on bool) {
		if on {
			for i := range set {
				set[i] = math.MaxUint64
			}
		}
	}
	fill(&b.passable, class&classPassable != 0)
	fill(&b.solid, class&classSolid != 0)
	fill(&b.standable, class&classStandable != 0)
	fill(&b.water, class&classWater != 0)
}

func (w *CachedWorld) bitsets(pos core.BlockPos) *sectionBitsets {
	sp := SmallChunkSectionPosOf(pos)
	fi := fastSectionIndex(sp)
	if b := w.fast[fi]; b != nil && b.pos == sp {
		return b
	}
	return w.otherBitsets(sp, fi)
}

func (w *CachedWorld) otherBitsets(sp SmallChunkSectionPos, fi int) *sectionBitsets {
	if b := w.fallback.get(sp); b != nil {
		return b
	}
	b := w.newBitsets(sp)
	if w.fast[fi] == nil {
		w.fast[fi] = b
	} else {
		w.fallback.put(b)
	}
	return b
}

// sectionTable holds the sections whose slot in fast is taken, by open
// addressing on their position; a search that spans more than 16 sections in
// a direction looks them up all the time, and as a map they took a seventh of
// a crowded run's search time.
type sectionTable struct {
	slots []*sectionBitsets
	count int
	shift uint
}

func (t *sectionTable) slot(sp SmallChunkSectionPos) uint64 {
	return (sp.Pack() * 0x9E3779B97F4A7C15) >> t.shift
}

func (t *sectionTable) get(sp SmallChunkSectionPos) *sectionBitsets {
	if t.count == 0 {
		return nil
	}
	mask := uint64(len(t.slots) - 1)
	for i := t.slot(sp); ; i = (i + 1) & mask {
		b := t.slots[i]
		if b == nil || b.pos == sp {
			return b
		}
	}
}

func (t *sectionTable) put(b *sectionBitsets) {
	if (t.count+1)*4 > len(t.slots)*3 {
		t.grow()
	}
	mask := uint64(len(t.slots) - 1)
	i := t.slot(b.pos)
	for t.slots[i] != nil {
		i = (i + 1) & mask
	}
	t.slots[i] = b
	t.count++
}

func (t *sectionTable) grow() {
	old := t.slots
	bits := uint(6)
	if len(old) > 0 {
		bits = uint(64-t.shift) + 1
	}
	t.slots = make([]*sectionBitsets, 1<<bits)
	t.shift = 64 - bits
	t.count = 0
	for _, b := range old {
		if b != nil {
			t.put(b)
		}
	}
}

func (t *sectionTable) reset() {
	if t.count > 0 {
		clear(t.slots)
		t.count = 0
	}
}

func (w *CachedWorld) IsBlockPassable(pos RelBlockPos) bool {
	return w.isBlockPosPassable(pos.Apply(w.origin))
}

func (w *CachedWorld) isBlockPosPassable(pos core.BlockPos) bool {
	return bitAt(&w.bitsets(pos).passable, sectionBlockIndex(pos))
}

func (w *CachedWorld) IsBlockWater(pos RelBlockPos) bool {
	p := pos.Apply(w.origin)
	return bitAt(&w.bitsets(p).water, sectionBlockIndex(p))
}

func (w *CachedWorld) IsBlockSolid(pos RelBlockPos) bool {
	return w.isBlockPosSolid(pos.Apply(w.origin))
}

func (w *CachedWorld) isBlockPosSolid(pos core.BlockPos) bool {
	return bitAt(&w.bitsets(pos).solid, sectionBlockIndex(pos))
}

func (w *CachedWorld) IsBlockStandable(pos RelBlockPos) bool {
	return w.isBlockPosStandable(pos.Apply(w.origin))
}

func (w *CachedWorld) isBlockPosStandable(pos core.BlockPos) bool {
	return bitAt(&w.bitsets(pos).standable, sectionBlockIndex(pos))
}

// GetBlockState is the block at pos, air where nothing is loaded. It is
// slower than the bitset checks.
func (w *CachedWorld) GetBlockState(pos RelBlockPos) block.State {
	return w.blockStateAt(pos.Apply(w.origin))
}

func (w *CachedWorld) blockStateAt(pos core.BlockPos) block.State {
	ref, index := w.withSection(SmallChunkSectionPosOf(pos))
	if ref == nil {
		return 0
	}
	return block.State(w.states(ref, index)[sectionBlockIndex(pos)])
}

// IsPassable reports whether the block and the one above it are passable.
func (w *CachedWorld) IsPassable(pos RelBlockPos) bool {
	return w.isPassableAt(pos.Apply(w.origin))
}

func (w *CachedWorld) isPassableAt(pos core.BlockPos) bool {
	b := w.bitsets(pos)
	if pos.Y&15 != 15 {
		return b.bodyFits(sectionBlockIndex(pos))
	}
	return bitAt(&b.passable, sectionBlockIndex(pos)) && w.isBlockPosPassable(pos.Up(1))
}

// The cell above is one XZ plane further in the same section when y&15 < 15.
func (b *sectionBitsets) bodyFits(i uint32) bool {
	return bitAt(&b.passable, i) && bitAt(&b.passable, i+256)
}

// IsStandable reports whether a bot can stand at pos: the block below is
// standable and the two at pos are passable.
func (w *CachedWorld) IsStandable(pos RelBlockPos) bool {
	p := pos.Apply(w.origin)
	return w.isBlockPosStandable(p.Down(1)) && w.isPassableAt(p)
}

// CostForPassing is the cost of breaking the block at pos and the one above.
func (w *CachedWorld) CostForPassing(pos RelBlockPos, mining *MiningCache) float32 {
	// With mining disabled a loaded cell costs either zero
	// or infinity. Read both bits together without indexing the mining cache.
	if !mining.CanMine() && pos.Y&15 != 15 {
		p := pos.Apply(w.origin)
		if b := w.bitsets(p); b.loaded {
			if b.bodyFits(sectionBlockIndex(p)) {
				return 0
			}
			return float32(math.Inf(1))
		}
	}
	return w.CostForBreakingBlock(pos, mining) + w.CostForBreakingBlock(pos.Up(1), mining)
}

// CostForStanding is CostForPassing where the block below is standable, and
// infinity elsewhere.
func (w *CachedWorld) CostForStanding(pos RelBlockPos, mining *MiningCache) float32 {
	if !w.IsBlockStandable(pos.Down(1)) {
		return float32(math.Inf(1))
	}
	return w.CostForPassing(pos, mining)
}

// FallDistance is the number of passable blocks below pos before a block
// that is not, or MaxUint32 when that reaches below the world.
func (w *CachedWorld) FallDistance(pos RelBlockPos) uint32 {
	distance := uint32(0)
	current := pos.Down(1)
	for w.IsBlockPassable(current) {
		distance++
		current = current.Down(1)
		if current.Y < w.minY {
			return math.MaxUint32
		}
	}
	return distance
}

func (w *CachedWorld) miningCostIndex(pos RelBlockPos) int {
	bits := w.miningCostBits
	mask := uint64(1)<<bits - 1
	return int((uint64(uint16(pos.X))&mask)<<(2*bits) | (uint64(uint16(pos.Z))&mask)<<bits | uint64(uint32(pos.Y))&mask)
}

// CostForBreakingBlock is the cost of breaking the block at pos: 0 when it
// is passable, infinity when it cannot or should not be broken.
func (w *CachedWorld) CostForBreakingBlock(pos RelBlockPos, mining *MiningCache) float32 {
	if !mining.CanMine() {
		p := pos.Apply(w.origin)
		if b := w.bitsets(p); b.loaded {
			if bitAt(&b.passable, sectionBlockIndex(p)) {
				return 0
			}
			return float32(math.Inf(1))
		}
	}
	// An absent section has no passable bits, but its break cost can be
	// zero. Keep the normal lookup (including a possible chunk cache miss).
	return w.cachedCostForBreakingBlock(pos, mining)
}

func (w *CachedWorld) cachedCostForBreakingBlock(pos RelBlockPos, mining *MiningCache) float32 {
	if w.miningCosts == nil {
		w.miningCosts = make([]miningCostEntry, 1<<(3*w.miningCostBits))
	}
	i := w.miningCostIndex(pos)
	key := pos.Pack()
	if e := &w.miningCosts[i]; e.gen == w.miningCostGen && e.pos == key {
		return e.cost
	}
	cost := w.uncachedCostForBreakingBlock(pos, mining)
	w.miningCosts[i] = miningCostEntry{pos: key, cost: cost, gen: w.miningCostGen}
	return cost
}

func (w *CachedWorld) uncachedCostForBreakingBlock(rel RelBlockPos, mining *MiningCache) float32 {
	if w.IsBlockPassable(rel) {
		return 0
	}
	inf := float32(math.Inf(1))
	pos := rel.Apply(w.origin)
	x, y, z := pos.X&15, pos.Y&15, pos.Z&15

	upInSection := y != 15
	northInSection := z != 0
	eastInSection := x != 15
	southInSection := z != 15
	westInSection := x != 0

	ref, index := w.withSection(SmallChunkSectionPosOf(pos))
	if ref == nil {
		if w.isBlockPosSolid(pos) {
			return inf
		}
		return 0
	}
	states := w.states(ref, index)
	at := func(x, y, z int32) block.State { return block.State(states[uint32(y)<<8|uint32(z)<<4|uint32(x)]) }

	fallingAbove := false
	cost := mining.CostFor(at(x, y, z))
	if cost == inf {
		return inf
	}
	if upInSection {
		up := at(x, y+1, z)
		if mining.IsLiquid(up) {
			return inf
		}
		if mining.IsFallingBlock(up) {
			fallingAbove = true
		}
	}
	if northInSection && mining.IsLiquid(at(x, y, z-1)) {
		return inf
	}
	if eastInSection && mining.IsLiquid(at(x+1, y, z)) {
		return inf
	}
	if southInSection && mining.IsLiquid(at(x, y, z+1)) {
		return inf
	}
	if westInSection && mining.IsLiquid(at(x-1, y, z)) {
		return inf
	}

	if !upInSection {
		up := w.blockStateAt(pos.Up(1))
		if mining.IsFallingBlock(up) {
			fallingAbove = true
		}
		if mining.IsLiquid(up) {
			return inf
		}
	}
	if !northInSection && mining.IsLiquid(w.blockStateAt(pos.North(1))) {
		return inf
	}
	if !eastInSection && mining.IsLiquid(w.blockStateAt(pos.East(1))) {
		return inf
	}
	if !southInSection && mining.IsLiquid(w.blockStateAt(pos.South(1))) {
		return inf
	}
	if !westInSection && mining.IsLiquid(w.blockStateAt(pos.West(1))) {
		return inf
	}

	if fallingAbove {
		cost += w.CostForBreakingBlock(rel.Up(1), mining)
	}
	return cost
}
