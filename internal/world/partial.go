package world

import (
	"iter"
	"slices"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
)

// PartialChunkStorage is one bot's window of chunks within its view
// distance, holding references into a shared ChunkStorage. Slots are a ring
// indexed by chunk position modulo the view range, so a chunk that comes into
// range replaces the one a view range away. It belongs to one bot and is not
// safe for concurrent use.
type PartialChunkStorage struct {
	chunks      []*SharedChunk
	viewCenter  core.ChunkPos
	chunkRadius uint32
	viewRange   uint32
}

func NewPartialChunkStorage(chunkRadius uint32) *PartialChunkStorage {
	viewRange := chunkRadius*2 + 1
	return &PartialChunkStorage{
		chunks:      make([]*SharedChunk, viewRange*viewRange),
		chunkRadius: chunkRadius,
		viewRange:   viewRange,
	}
}

// UpdateViewCenter follows a set chunk cache center packet. Chunks that leave
// the range stay until a chunk replaces their slot, as in azalea.
func (p *PartialChunkStorage) UpdateViewCenter(center core.ChunkPos) { p.viewCenter = center }

func (p *PartialChunkStorage) ViewCenter() core.ChunkPos { return p.viewCenter }

func (p *PartialChunkStorage) ViewRange() uint32 { return p.viewRange }

func (p *PartialChunkStorage) ChunkRadius() uint32 { return p.chunkRadius }

func remEuclid(a, b int32) int32 {
	r := a % b
	if r < 0 {
		r += b
	}
	return r
}

func divEuclid(a, b int32) int32 {
	q := a / b
	if a%b < 0 {
		q--
	}
	return q
}

func (p *PartialChunkStorage) IndexFromChunkPos(pos core.ChunkPos) int {
	viewRange := int32(p.viewRange)
	return int(remEuclid(pos.X, viewRange)*viewRange + remEuclid(pos.Z, viewRange))
}

func (p *PartialChunkStorage) ChunkPosFromIndex(index int) core.ChunkPos {
	viewRange := int32(p.viewRange)
	baseX := divEuclid(p.viewCenter.X, viewRange) * viewRange
	baseZ := divEuclid(p.viewCenter.Z, viewRange) * viewRange
	return core.ChunkPos{X: baseX + int32(index)/viewRange, Z: baseZ + int32(index)%viewRange}
}

func absDiff(a, b int32) uint32 {
	if a > b {
		return uint32(a) - uint32(b)
	}
	return uint32(b) - uint32(a)
}

func InRangeForViewCenterAndRadius(pos, center core.ChunkPos, chunkRadius uint32) bool {
	return absDiff(pos.X, center.X) <= chunkRadius && absDiff(pos.Z, center.Z) <= chunkRadius
}

func (p *PartialChunkStorage) InRange(pos core.ChunkPos) bool {
	return InRangeForViewCenterAndRadius(pos, p.viewCenter, p.chunkRadius)
}

// SetBlockState sets the block in the shared storage, as azalea does, whether
// or not this bot holds the chunk.
func (p *PartialChunkStorage) SetBlockState(pos core.BlockPos, state block.State, storage *ChunkStorage) (block.State, bool) {
	return storage.SetBlockState(pos, state)
}

func (p *PartialChunkStorage) ReplaceWithPacketData(pos core.ChunkPos, sections []byte, heightmaps []HeightmapData, storage *ChunkStorage, biomes Strategy) error {
	if !p.InRange(pos) {
		return nil
	}
	r := buf.NewReader(sections)
	chunk := ReadChunk(r, storage.Height(), storage.MinY(), heightmaps, biomes)
	if err := r.Err(); err != nil {
		return err
	}
	p.Set(pos, chunk, storage)
	return nil
}

// ReceiveChunk handles a level chunk packet as azalea-client does: a chunk
// another bot already loaded into the shared storage is referenced without
// parsing it again, unless this bot holds it already.
func (p *PartialChunkStorage) ReceiveChunk(pos core.ChunkPos, d ChunkData, storage *ChunkStorage, biomes Strategy) error {
	if !p.InRange(pos) {
		return nil
	}
	if p.LimitedGet(pos) == nil {
		if shared := storage.Acquire(pos); shared != nil {
			p.replaceSlot(pos, shared)
			return nil
		}
	}
	chunk, err := ReadChunkFromData(d, storage.Height(), storage.MinY(), biomes)
	if err != nil {
		return err
	}
	p.Set(pos, chunk, storage)
	return nil
}

func (p *PartialChunkStorage) Has(pos core.ChunkPos) bool { return p.LimitedGet(pos) != nil }

func (p *PartialChunkStorage) LimitedGet(pos core.ChunkPos) *SharedChunk {
	if !p.InRange(pos) {
		return nil
	}
	c := p.chunks[p.IndexFromChunkPos(pos)]
	if c != nil && c.pos != pos {
		return nil
	}
	return c
}

func (p *PartialChunkStorage) Set(pos core.ChunkPos, chunk Chunk, storage *ChunkStorage) {
	if !p.InRange(pos) {
		return
	}
	p.replaceSlot(pos, storage.Upsert(pos, chunk))
}

// LimitedSet references a chunk that is already in a shared storage; nil
// unloads the slot. It reports false when c has gone from its storage.
func (p *PartialChunkStorage) LimitedSet(pos core.ChunkPos, c *SharedChunk) bool {
	if !p.InRange(pos) {
		return true
	}
	if c != nil && !c.owner.Retain(c) {
		return false
	}
	p.replaceSlot(pos, c)
	return true
}

func (p *PartialChunkStorage) Unload(pos core.ChunkPos) { p.LimitedSet(pos, nil) }

func (p *PartialChunkStorage) replaceSlot(pos core.ChunkPos, c *SharedChunk) {
	index := p.IndexFromChunkPos(pos)
	old := p.chunks[index]
	p.chunks[index] = c
	if old != nil {
		old.owner.Release(old)
	}
}

func (p *PartialChunkStorage) Chunks() iter.Seq2[int, *SharedChunk] { return slices.All(p.chunks) }

func (p *PartialChunkStorage) Reset() {
	for i, c := range p.chunks {
		if c != nil {
			p.chunks[i] = nil
			c.owner.Release(c)
		}
	}
	p.viewCenter = core.ChunkPos{}
}
