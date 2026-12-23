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
	// Only set on the search's private copy, never in stateClasses.
	classPriced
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

// A section stores one classification byte per cell in YZX order. A
// lookup can test any combination of flags without unpacking bit planes.
type sectionClasses struct {
	pos      SmallChunkSectionPos
	loaded   bool
	hasPrice bool
	common   float32
	costs    *sectionCosts
	cells    [sectionBlocks]uint8
}

const fastSectionsSize = 16 * 16 * 16

func fastSectionIndex(p SmallChunkSectionPos) int {
	return int(uint32(p.Y)&15) + int(uint16(p.X)&15)*16 + int(uint16(p.Z)&15)*256
}

const maxViewDistance = 32

// sectionStates is a section's block states; azalea's states are 16 bits too.
type sectionStates [sectionBlocks]uint16

// chunkRef is a chunk in the world view's chunk cache. Sections are read
// from the live chunk under its lock when first needed, rather than copying
// the whole chunk on first use as azalea does; a static world reads the
// same either way.
type chunkRef struct {
	pos      core.ChunkPos
	chunk    *world.SharedChunk
	count    int
	sections []*sectionStates
	// One bit per decoded section whose palette rules out liquid and
	// falling neighbors. Higher sections keep individual hazard checks.
	noHazards uint64
}

// Allocate a page only for sections with more than one price. A classPriced
// bit in the matching cell distinguishes a cached zero from an unseen cost.
type sectionCosts [sectionBlocks]float32

// CachedWorld is the pathfinder's view of a world during one search:
// positions are relative to an origin, and each chunk section's blocks are
// classified the first time they are looked at. It belongs to
// one goroutine; Release returns it for reuse.
type CachedWorld struct {
	origin core.BlockPos
	minY   int32
	world  *world.World

	bounded   [maxViewDistance * maxViewDistance]*chunkRef
	refs      sectionPool[chunkRef]
	unbounded map[core.ChunkPos]*chunkRef

	fast     [fastSectionsSize]*sectionClasses
	fallback sectionTable

	classes    sectionPool[sectionClasses]
	statesPool sectionPool[sectionStates]
	prices     sectionPool[sectionCosts]
	keepCosts  int

	// The search and its reconstruction share one caller. Do not keep
	// a custom callback, a mining menu or move pointers across searches.
	caller successorsCaller
	edges  [16]Edge
}

const maxPooledSections = 256

// Allocate only what a small search touches, then group sections in
// fours. Pages have stable addresses even when the directory grows.
// The caller overwrites the contents or resets its validity bits.
type sectionPool[T any] struct {
	items []*T
	used  int
}

func (p *sectionPool[T]) take() *T {
	if p.used == len(p.items) {
		if p.used < 8 {
			p.items = append(p.items, new(T))
		} else {
			group := new([4]T)
			for i := range group {
				p.items = append(p.items, &group[i])
			}
		}
	}
	item := p.items[p.used]
	p.used++
	return item
}

func (p *sectionPool[T]) reset(limit int) {
	p.items = trimPooled(p.items, limit)
	p.used = 0
}

// Keep the former 4 MiB and 64 KiB pool budgets. An active search can
// borrow up to twice its budget before falling back to on-demand pricing.
const (
	fullCostPages  = 256
	shortCostPages = 4
)

var cachedWorlds = [2]keptPool[CachedWorld]{
	{limit: 4, fresh: func() *CachedWorld { return &CachedWorld{keepCosts: fullCostPages} }},
	{limit: 8, fresh: func() *CachedWorld { return &CachedWorld{keepCosts: shortCostPages} }},
}

// NewCachedWorld is a view of w for a search from origin.
func NewCachedWorld(w *world.World, origin core.BlockPos) *CachedWorld {
	return newCachedWorld(w, origin, false)
}

func newCachedWorld(w *world.World, origin core.BlockPos, small bool) *CachedWorld {
	pool := 0
	if small {
		pool = 1
	}
	c := cachedWorlds[pool].get()
	c.origin = origin
	c.world = w
	c.minY = w.MinY()
	return c
}

// Release returns the view for reuse; it must not be used afterwards.
func (w *CachedWorld) Release() {
	w.reset()
	pool := 0
	if w.keepCosts == shortCostPages {
		pool = 1
	}
	cachedWorlds[pool].put(w)
}

func (w *CachedWorld) reset() {
	if w.caller.fn != nil {
		w.caller = successorsCaller{}
		clear(w.edges[:])
	}
	// Each occupied slot has a stable entry in refs, even after
	// migration to the map. Repeated clears on a collision are harmless.
	for _, ref := range w.refs.items[:w.refs.used] {
		w.bounded[chunkSlot(ref.pos)] = nil
		ref.chunk = nil
		ref.noHazards = 0
		clear(ref.sections)
		// Retain only ordinary height directories.
		if cap(ref.sections) > 32 {
			ref.sections = nil
		}
	}
	w.refs.reset(maxPooledSections)
	clear(w.unbounded)
	// most views touch a few sections, so only their slots are cleared rather than the whole array
	for _, b := range w.classes.items[:w.classes.used] {
		b.costs = nil
		if fi := fastSectionIndex(b.pos); w.fast[fi] == b {
			w.fast[fi] = nil
		}
	}
	w.fallback.reset()
	w.classes.reset(maxPooledSections / 2)
	w.statesPool.reset(maxPooledSections)
	w.prices.reset(w.keepCosts)
	w.world = nil
}

func trimPooled[T any](free []*T, limit int) []*T {
	if len(free) > limit {
		clear(free[limit:])
		free = free[:limit]
	}
	return free
}

func (w *CachedWorld) Origin() core.BlockPos { return w.origin }

func chunkSlot(p core.ChunkPos) int {
	// maxViewDistance is a power of two. Masking also wraps negative chunks.
	const mask = maxViewDistance - 1
	return int((p.X&mask)*maxViewDistance + (p.Z & mask))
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

	cacheIndex := chunkSlot(cp)
	var ref *chunkRef
	if len(w.unbounded) == 0 {
		ref = w.bounded[cacheIndex]
		if ref != nil && ref.pos != cp {
			// Keep existing references stable. The first collision itself
			// remains a miss, just as in azalea's bounded cache.
			if w.unbounded == nil {
				w.unbounded = make(map[core.ChunkPos]*chunkRef)
			}
			for _, r := range w.refs.items[:w.refs.used] {
				w.unbounded[r.pos] = r
			}
			return nil, 0
		}
	} else {
		ref = w.unbounded[cp]
	}
	if ref != nil {
		if index >= ref.count {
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
	ref = w.refs.take()
	ref.pos, ref.chunk, ref.count = cp, chunk, count
	if len(w.unbounded) == 0 {
		w.bounded[cacheIndex] = ref
	} else {
		w.unbounded[cp] = ref
	}
	return ref, index
}

// states is the section's blocks, read from the chunk the first time.
func (w *CachedWorld) states(ref *chunkRef, index int) *sectionStates {
	// Walk-only searches often never ask for a raw block state.
	if len(ref.sections) != ref.count {
		if cap(ref.sections) < ref.count {
			ref.sections = make([]*sectionStates, ref.count)
		} else {
			ref.sections = ref.sections[:ref.count]
		}
	}
	if s := ref.sections[index]; s != nil {
		return s
	}
	s := w.statesPool.take()
	ref.chunk.Read(func(c *world.Chunk) {
		if index >= len(c.Sections) {
			*s = sectionStates{}
			return
		}
		if decodeStates(&c.Sections[index].States, s) {
			ref.noHazards |= uint64(1) << index
		}
	})
	ref.sections[index] = s
	return s
}

// Uniform sections have no palette indices to unpack. Double the filled
// prefix with each copy so the bulk of the work uses contiguous copies.
func fillSection[T uint8 | uint16 | float32](dst []T, value T) {
	dst[0] = value
	for n := 1; n < len(dst); n *= 2 {
		copy(dst[n:], dst[:n])
	}
}

// Report hazard absence from the same snapshot as the raw states.
// The earlier class snapshot can predate a change in the live chunk.
func decodeStates(c *world.PalettedContainer[block.State], out *sectionStates) bool {
	if c.Kind() == world.SingleValue {
		state := c.Get(0)
		fillSection(out[:], uint16(state))
		return classOf(state)&(classLiquid|classFalling) == 0
	}
	ids := (*[sectionBlocks]uint16)(out)
	if c.Kind() == world.Global {
		readPaletteIDs(c.Storage(), ids)
		return false
	}
	var palette [256]uint16
	var flags uint8
	for i, state := range c.Palette() {
		palette[i] = uint16(state)
		flags |= classOf(state)
	}
	storage := c.Storage()
	if storage.Bits() == 4 && len(storage.Data()) == sectionBlocks/16 {
		decodeRows(storage.Data(), &palette, ids)
	} else {
		readPaletteIDs(storage, ids)
		for i, id := range ids {
			out[i] = palette[id&255]
		}
	}
	return flags&(classLiquid|classFalling) == 0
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

func (w *CachedWorld) newClasses(sp SmallChunkSectionPos) *sectionClasses {
	b := w.classes.take()
	// Uniform and four-bit sections overwrite every cell. Clear only
	// missing sections and formats that can leave invalid entries unwritten.
	b.pos, b.loaded, b.hasPrice, b.common, b.costs = sp, false, false, 0, nil
	ref, index := w.withSection(sp)
	if ref == nil {
		clear(b.cells[:])
		return b
	}
	ref.chunk.Read(func(c *world.Chunk) {
		if index >= len(c.Sections) {
			clear(b.cells[:])
			return
		}
		b.loaded = true
		states := &c.Sections[index].States
		if states.Kind() == world.SingleValue {
			fillSection(b.cells[:], classOf(states.Get(0)))
			return
		}
		if states.Kind() == world.Global {
			clear(b.cells[:])
			classes := stateClasses()
			storage := states.Storage()
			if storage.Bits() == 16 && len(storage.Data()) == sectionBlocks/4 {
				for i, word := range storage.Data() {
					for j := range 4 {
						id := uint16(word)
						if int(id) < len(classes) {
							b.cells[4*i+j] = classes[id]
						}
						word >>= 16
					}
				}
				return
			}
			var ids [sectionBlocks]uint16
			readPaletteIDs(states.Storage(), &ids)
			for i, id := range ids {
				if int(id) < len(classes) {
					b.cells[i] = classes[id]
				}
			}
			return
		}
		// Decode palette indices directly into class bytes. A missing
		// palette entry has the same class as block state zero.
		storage := states.Storage()
		bits := storage.Bits()
		var palette [256]uint8
		air := classOf(0)
		for i := range min(1<<bits, len(palette)) {
			palette[i] = air
		}
		for i, state := range states.Palette() {
			palette[i] = classOf(state)
		}
		if bits == 4 && len(storage.Data()) == sectionBlocks/16 {
			decodeRows(storage.Data(), &palette, &b.cells)
			return
		}
		if bits == 0 || len(storage.Data()) == 0 {
			fillSection(b.cells[:], palette[0])
			return
		}
		clear(b.cells[:])
		perWord := 64 / bits
		mask := uint64(1)<<bits - 1
		i := 0
		for _, word := range storage.Data() {
			for range perWord {
				if i == len(b.cells) {
					return
				}
				b.cells[i] = palette[uint8(word&mask)]
				word >>= bits
				i++
			}
		}
	})
	return b
}

// A four-bit palette packs one whole X row into a word. Adjacent
// rows often repeat (air, floors, walls), so decode each run once.
func decodeRows[T uint8 | uint16](words []uint64, palette *[256]T, cells *[sectionBlocks]T) {
	var row [16]T
	var last uint64
	for i := 0; i < len(words); {
		word := words[i]
		if i == 0 || word != last {
			last = word
			for j := range row {
				row[j] = palette[word&15]
				word >>= 4
			}
		}
		// Floors and air often span many identical rows. Write four
		// together when possible without rescanning the rest of the run.
		if i+4 <= len(words) && words[i+1] == last && words[i+2] == last && words[i+3] == last {
			dst := cells[i*16 : i*16+64]
			*(*[16]T)(dst) = row
			*(*[16]T)(dst[16:]) = row
			*(*[16]T)(dst[32:]) = row
			*(*[16]T)(dst[48:]) = row
			i += 4
		} else {
			*(*[16]T)(cells[i*16:]) = row
			i++
		}
	}
}

func (w *CachedWorld) section(pos core.BlockPos) *sectionClasses {
	sp := SmallChunkSectionPosOf(pos)
	fi := fastSectionIndex(sp)
	if b := w.fast[fi]; b != nil && b.pos == sp {
		return b
	}
	return w.otherClasses(sp, fi)
}

func (w *CachedWorld) otherClasses(sp SmallChunkSectionPos, fi int) *sectionClasses {
	if b := w.fallback.get(sp); b != nil {
		return b
	}
	b := w.newClasses(sp)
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
	slots []*sectionClasses
	count int
	shift uint
}

func (t *sectionTable) slot(sp SmallChunkSectionPos) uint64 {
	return (sp.Pack() * 0x9E3779B97F4A7C15) >> t.shift
}

func (t *sectionTable) get(sp SmallChunkSectionPos) *sectionClasses {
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

func (t *sectionTable) put(b *sectionClasses) {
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
	t.slots = make([]*sectionClasses, 1<<bits)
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
	return w.section(pos).cells[sectionBlockIndex(pos)]&classPassable != 0
}

func (w *CachedWorld) IsBlockWater(pos RelBlockPos) bool {
	p := pos.Apply(w.origin)
	return w.section(p).cells[sectionBlockIndex(p)]&classWater != 0
}

func (w *CachedWorld) IsBlockSolid(pos RelBlockPos) bool {
	return w.isBlockPosSolid(pos.Apply(w.origin))
}

func (w *CachedWorld) isBlockPosSolid(pos core.BlockPos) bool {
	return w.section(pos).cells[sectionBlockIndex(pos)]&classSolid != 0
}

func (w *CachedWorld) IsBlockStandable(pos RelBlockPos) bool {
	return w.isBlockPosStandable(pos.Apply(w.origin))
}

func (w *CachedWorld) isBlockPosStandable(pos core.BlockPos) bool {
	return w.section(pos).cells[sectionBlockIndex(pos)]&classStandable != 0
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
	b := w.section(pos)
	if pos.Y&15 != 15 {
		return b.bodyFits(sectionBlockIndex(pos))
	}
	return b.cells[sectionBlockIndex(pos)]&classPassable != 0 && w.isBlockPosPassable(pos.Up(1))
}

// The cell above is one XZ plane further in the same section when y&15 < 15.
func (b *sectionClasses) bodyFits(i uint32) bool {
	return b.cells[i]&b.cells[i+256]&classPassable != 0
}

// IsStandable reports whether a bot can stand at pos: the block below is
// standable and the two at pos are passable.
func (w *CachedWorld) IsStandable(pos RelBlockPos) bool {
	p := pos.Apply(w.origin)
	if y := p.Y & 15; y != 0 && y != 15 {
		b := w.section(p)
		i := sectionBlockIndex(p)
		return b.cells[i-256]&classStandable != 0 && b.bodyFits(i)
	}
	return w.isBlockPosStandable(p.Down(1)) && w.isPassableAt(p)
}

// CostForPassing is the cost of breaking the block at pos and the one above.
func (w *CachedWorld) CostForPassing(pos RelBlockPos, mining *MiningCache) float32 {
	if pos.Y&15 != 15 {
		p := pos.Apply(w.origin)
		return w.passage(w.section(p), sectionBlockIndex(p), pos, mining)
	}
	return w.CostForBreakingBlock(pos, mining) + w.CostForBreakingBlock(pos.Up(1), mining)
}

// The caller has both feet and head in this section. Price the feet
// first: a falling block above may price the head recursively.
func (w *CachedWorld) passage(b *sectionClasses, i uint32, pos RelBlockPos, mining *MiningCache) float32 {
	both := b.cells[i] & b.cells[i+256]
	if both&classPassable != 0 {
		return 0
	}
	if !mining.CanMine() && b.loaded {
		return inf32
	}
	if both&classPriced != 0 {
		if b.costs == nil {
			return b.common + b.common
		}
		return b.costs[i] + b.costs[i+256]
	}
	// Mixed air and rock is common in caves. Only the blocked cell
	// needs pricing, even if breaking it also evaluates a falling block.
	if b.cells[i]&classPassable != 0 {
		return w.breakCost(b, i+256, pos.Up(1), mining)
	}
	if b.cells[i+256]&classPassable != 0 {
		return w.breakCost(b, i, pos, mining)
	}
	return w.breakCost(b, i, pos, mining) + w.breakCost(b, i+256, pos.Up(1), mining)
}

// CostForStanding is CostForPassing where the block below is standable, and
// infinity elsewhere.
func (w *CachedWorld) CostForStanding(pos RelBlockPos, mining *MiningCache) float32 {
	// In the interior a single section lookup covers floor, feet and head.
	if y := pos.Y & 15; y != 0 && y != 15 {
		p := pos.Apply(w.origin)
		b := w.section(p)
		i := sectionBlockIndex(p)
		if b.cells[i-256]&classStandable == 0 {
			return inf32
		}
		return w.passage(b, i, pos, mining)
	}
	if !w.IsBlockStandable(pos.Down(1)) {
		return float32(math.Inf(1))
	}
	return w.CostForPassing(pos, mining)
}

// FallDistance is the number of passable blocks below pos before a block
// that is not, or MaxUint32 when that reaches below the world.
func (w *CachedWorld) FallDistance(pos RelBlockPos) uint32 {
	return w.fallDistance(pos, math.MaxUint32)
}

// shortFall counts at most four passable cells, starting at i.
// The caller has checked that all four are in this section.
func (b *sectionClasses) shortFall(i uint32) uint32 {
	if b.cells[i]&classPassable == 0 {
		return 0
	}
	if b.cells[i-256]&classPassable == 0 {
		return 1
	}
	if b.cells[i-512]&classPassable == 0 {
		return 2
	}
	if b.cells[i-768]&classPassable == 0 {
		return 3
	}
	return 4
}

// No descent moves land more than three blocks down. The fourth
// passable cell is enough to reject the landing, even over a deep shaft.
func (w *CachedWorld) fallDistance(pos RelBlockPos, limit uint32) uint32 {
	distance := uint32(0)
	current := pos.Down(1).Apply(w.origin)
	if limit == 4 && current.Y&15 >= 3 && current.Y-3 >= w.minY {
		return w.section(current).shortFall(sectionBlockIndex(current))
	}
	for {
		b := w.section(current)
		// Keep the same section until the column crosses its bottom.
		for i := sectionBlockIndex(current); ; i -= 256 {
			if b.cells[i]&classPassable == 0 {
				return distance
			}
			distance++
			if distance == limit {
				return distance
			}
			current.Y--
			if current.Y < w.minY {
				return math.MaxUint32
			}
			if i < 256 {
				break
			}
		}
	}
}

// CostForBreakingBlock is the cost of breaking the block at pos: 0 when it
// is passable, infinity when it cannot or should not be broken.
func (w *CachedWorld) CostForBreakingBlock(pos RelBlockPos, mining *MiningCache) float32 {
	p := pos.Apply(w.origin)
	return w.breakCost(w.section(p), sectionBlockIndex(p), pos, mining)
}

func (w *CachedWorld) breakCost(b *sectionClasses, i uint32, pos RelBlockPos, mining *MiningCache) float32 {
	flags := b.cells[i]
	if flags&classPassable != 0 {
		return 0
	}
	if !mining.CanMine() && b.loaded {
		return inf32
	}
	if flags&classPriced != 0 {
		if b.costs == nil {
			return b.common
		}
		return b.costs[i]
	}
	return w.priceBlock(b, i, pos, mining)
}

func (w *CachedWorld) priceBlock(b *sectionClasses, i uint32, pos RelBlockPos, mining *MiningCache) float32 {
	cost := w.nonPassableCost(pos, mining)
	// The price includes nearby hazards and falling blocks. Share only
	// identical results, and keep a validity bit for every evaluated cell.
	switch {
	case b.costs != nil:
		b.costs[i] = cost
	case !b.hasPrice:
		b.common, b.hasPrice = cost, true
	case math.Float32bits(cost) != math.Float32bits(b.common):
		if w.prices.used >= 2*w.keepCosts {
			return cost
		}
		b.costs = w.prices.take()
		fillSection(b.costs[:], b.common)
		b.costs[i] = cost
	}
	b.cells[i] |= classPriced
	return cost
}

func (w *CachedWorld) nonPassableCost(rel RelBlockPos, mining *MiningCache) float32 {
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
	if ref.noHazards&(uint64(1)<<index) != 0 && upInSection && northInSection && eastInSection && southInSection && westInSection {
		return cost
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
