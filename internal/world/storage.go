package world

import (
	"sync"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry/data"
)

type SharedChunk struct {
	mu    sync.RWMutex
	chunk Chunk
	owner *ChunkStorage
	pos   core.ChunkPos
	refs  int
}

func (c *SharedChunk) Pos() core.ChunkPos { return c.pos }

func (c *SharedChunk) Read(fn func(*Chunk)) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	fn(&c.chunk)
}

func (c *SharedChunk) Write(fn func(*Chunk)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fn(&c.chunk)
}

func (c *SharedChunk) GetBlockState(pos core.ChunkBlockPos) (block.State, bool) {
	c.mu.RLock()
	state, ok := blockStateFromSections(c.chunk.Sections, pos, c.owner.minY)
	c.mu.RUnlock()
	return state, ok
}

// storageShards spreads the position map over locks so bots looking up
// blocks in parallel do not all contend on one reader count.
const storageShards = 64

type storageShard struct {
	mu     sync.RWMutex
	chunks map[uint64]*SharedChunk
	_      [32]byte
}

// ChunkStorage is the chunks of one world shared by every bot in it: azalea's
// WeakChunkStorage. A chunk stays while a PartialChunkStorage references it
// and goes when the last reference is released, as a Weak goes when the
// last Arc drops. The count is explicit because Go has no destructors: every
// Upsert or Acquire is paired with one Release, which the partial storages
// do when they replace, unload or reset a slot.
type ChunkStorage struct {
	shards [storageShards]storageShard
	height uint32
	minY   int32
}

func NewChunkStorage(height uint32, minY int32) *ChunkStorage {
	s := &ChunkStorage{height: height, minY: minY}
	for i := range s.shards {
		s.shards[i].chunks = map[uint64]*SharedChunk{}
	}
	return s
}

func NewDefaultChunkStorage() *ChunkStorage { return NewChunkStorage(384, -64) }

func (s *ChunkStorage) MinY() int32 { return s.minY }

func (s *ChunkStorage) Height() uint32 { return s.height }

func (s *ChunkStorage) shard(pos core.ChunkPos) *storageShard {
	h := uint32(pos.X)*0x9E3779B1 ^ uint32(pos.Z)*0x85EBCA77
	return &s.shards[h>>26]
}

// Get is the loaded chunk at pos, or nil. It takes no reference: the chunk
// may be unloaded from the storage while the caller uses it, which is safe
// but means later changes to it are no longer shared.
func (s *ChunkStorage) Get(pos core.ChunkPos) *SharedChunk {
	sh := s.shard(pos)
	sh.mu.RLock()
	c := sh.chunks[pos.Pack()]
	sh.mu.RUnlock()
	return c
}

func (s *ChunkStorage) Acquire(pos core.ChunkPos) *SharedChunk {
	sh := s.shard(pos)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	c := sh.chunks[pos.Pack()]
	if c != nil {
		c.refs++
	}
	return c
}

// Upsert stores chunk at pos and returns it with a reference for the caller
// to Release. A chunk already loaded there takes chunk's contents in place,
// so every bot holding it sees them.
func (s *ChunkStorage) Upsert(pos core.ChunkPos, chunk Chunk) *SharedChunk {
	sh := s.shard(pos)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if c := sh.chunks[pos.Pack()]; c != nil {
		c.mu.Lock()
		c.chunk = chunk
		c.mu.Unlock()
		c.refs++
		return c
	}
	c := &SharedChunk{chunk: chunk, owner: s, pos: pos, refs: 1}
	sh.chunks[pos.Pack()] = c
	return c
}

func (s *ChunkStorage) Retain(c *SharedChunk) bool {
	sh := s.shard(c.pos)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if c.refs == 0 || sh.chunks[c.pos.Pack()] != c {
		return false
	}
	c.refs++
	return true
}

func (s *ChunkStorage) Release(c *SharedChunk) {
	sh := s.shard(c.pos)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if c.refs == 0 {
		return
	}
	c.refs--
	if c.refs == 0 && sh.chunks[c.pos.Pack()] == c {
		delete(sh.chunks, c.pos.Pack())
	}
}

func (s *ChunkStorage) Len() int {
	n := 0
	for i := range s.shards {
		sh := &s.shards[i]
		sh.mu.RLock()
		n += len(sh.chunks)
		sh.mu.RUnlock()
	}
	return n
}

func (s *ChunkStorage) Positions() []core.ChunkPos {
	var out []core.ChunkPos
	for i := range s.shards {
		sh := &s.shards[i]
		sh.mu.RLock()
		for _, c := range sh.chunks {
			out = append(out, c.pos)
		}
		sh.mu.RUnlock()
	}
	return out
}

func (s *ChunkStorage) GetBlockState(pos core.BlockPos) (block.State, bool) {
	cp := core.ChunkPos{X: pos.X >> 4, Z: pos.Z >> 4}
	sh := s.shard(cp)
	sh.mu.RLock()
	c := sh.chunks[cp.Pack()]
	sh.mu.RUnlock()
	if c == nil {
		return 0, false
	}
	c.mu.RLock()
	state, ok := blockStateFromSections(c.chunk.Sections, core.ChunkBlockPos{X: uint8(pos.X & 15), Y: pos.Y, Z: uint8(pos.Z & 15)}, s.minY)
	c.mu.RUnlock()
	return state, ok
}

// ReadBlocks copies the states of the box from lo to hi, both included, into
// dst, x varying fastest, then y, then z. dst must be exactly the box's
// volume. Blocks that are not loaded read as missing. Each chunk the box
// touches is locked once, where GetBlockState takes two locks for every block.
func (s *ChunkStorage) ReadBlocks(lo, hi core.BlockPos, missing block.State, dst []block.State) {
	for i := range dst {
		dst[i] = missing
	}
	width, height := int(hi.X-lo.X)+1, int(hi.Y-lo.Y)+1
	for cz := lo.Z >> 4; cz <= hi.Z>>4; cz++ {
		for cx := lo.X >> 4; cx <= hi.X>>4; cx++ {
			c := s.Get(core.ChunkPos{X: cx, Z: cz})
			if c == nil {
				continue
			}
			x0, x1 := max(lo.X, cx<<4), min(hi.X, cx<<4|15)
			z0, z1 := max(lo.Z, cz<<4), min(hi.Z, cz<<4|15)
			c.mu.RLock()
			for y := max(lo.Y, s.minY); y <= hi.Y; y++ {
				index := SectionIndex(y, s.minY)
				if index >= uint32(len(c.chunk.Sections)) {
					break
				}
				states := &c.chunk.Sections[index].States
				if states.kind == SingleValue && states.values[0] == missing {
					continue
				}
				for z := z0; z <= z1; z++ {
					row := (int(z-lo.Z)*height + int(y-lo.Y)) * width
					states.GetRun(int(y&15)<<8|int(z&15)<<4|int(x0&15), dst[row+int(x0-lo.X):row+int(x1-lo.X)+1])
				}
			}
			c.mu.RUnlock()
		}
	}
}

func (s *ChunkStorage) SetBlockState(pos core.BlockPos, state block.State) (block.State, bool) {
	if pos.Y < s.minY || pos.Y >= s.minY+int32(s.height) {
		return 0, false
	}
	c := s.Get(pos.ChunkPos())
	if c == nil {
		return 0, false
	}
	c.mu.Lock()
	previous := c.chunk.GetAndSetBlockState(pos.ChunkBlockPos(), state, s.minY)
	c.mu.Unlock()
	return previous, true
}

func (s *ChunkStorage) GetFluidState(pos core.BlockPos) (block.FluidState, bool) {
	state, ok := s.GetBlockState(pos)
	if !ok {
		return block.FluidState{}, false
	}
	return state.Fluid(), true
}

func (s *ChunkStorage) GetBiome(pos core.BlockPos) (data.Biome, bool) {
	c := s.Get(pos.ChunkPos())
	if c == nil {
		return 0, false
	}
	c.mu.RLock()
	biome, ok := c.chunk.GetBiome(pos.ChunkBlockPos(), s.minY)
	c.mu.RUnlock()
	return biome, ok
}
