package world

import (
	"cmp"
	"iter"
	"math/bits"
	"slices"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

// BlockStates is a set of block states, azalea's BlockStates. It is a bitset
// over every state id so a membership test costs one load.
type BlockStates struct{ words []uint64 }

func NewBlockStates(states ...block.State) BlockStates {
	s := BlockStates{words: make([]uint64, (block.StateCount+63)/64)}
	for _, st := range states {
		s.Add(st)
	}
	return s
}

func BlockKindStates(kinds ...registry.BlockKind) BlockStates {
	s := NewBlockStates()
	for _, k := range kinds {
		first, count := block.States(k)
		for i := range count {
			s.Add(first + block.State(i))
		}
	}
	return s
}

func (s *BlockStates) Add(state block.State) {
	if state.Valid() {
		s.words[state/64] |= 1 << (state % 64)
	}
}

func (s BlockStates) Contains(state block.State) bool {
	return uint32(state)/64 < uint32(len(s.words)) && s.words[state/64]&(1<<(state%64)) != 0
}

func (s BlockStates) Len() int {
	n := 0
	for _, w := range s.words {
		n += bits.OnesCount64(w)
	}
	return n
}

func (s BlockStates) IsEmpty() bool { return s.Len() == 0 }

func (w *World) FindBlock(nearestTo core.BlockPos, states BlockStates) (core.BlockPos, bool) {
	return NewFindBlocks(nearestTo, w.Chunks, states).Next()
}

// FindBlocks yields the blocks in states nearest to nearestTo first, by
// Manhattan distance; blocks at equal distance come in no set order.
func (w *World) FindBlocks(nearestTo core.BlockPos, states BlockStates) iter.Seq[core.BlockPos] {
	return seq(NewFindBlocks(nearestTo, w.Chunks, states).Next)
}

type FindBlocks struct {
	chunks        *ChunkStorage
	chunkIterator *ChunkIterator
	states        BlockStates
	queued        []core.BlockPos
	nearestTo     core.BlockPos
	startChunk    core.ChunkPos
}

func NewFindBlocks(nearestTo core.BlockPos, chunks *ChunkStorage, states BlockStates) *FindBlocks {
	start := nearestTo.ChunkPos()
	return &FindBlocks{
		chunks:        chunks,
		chunkIterator: NewChunkIterator(start, 32),
		states:        states,
		nearestTo:     nearestTo,
		startChunk:    start,
	}
}

type foundBlock struct {
	pos      core.BlockPos
	distance uint32
}

func (f *FindBlocks) Next() (core.BlockPos, bool) {
	if pos, ok := f.pop(); ok {
		return pos, true
	}
	var found []foundBlock
	var nearest core.BlockPos
	var nearestDistance uint32
	haveNearest := false
	for {
		chunkPos, ok := f.chunkIterator.Next()
		if !ok {
			break
		}
		// An unloaded chunk is skipped rather than ending the search: loaded
		// chunks may lie beyond it.
		shared := f.chunks.Get(chunkPos)
		if shared == nil {
			continue
		}
		shared.Read(func(chunk *Chunk) {
			FindBlocksInChunk(f.states, chunkPos, chunk, f.chunks.MinY(), func(pos core.BlockPos) {
				distance := f.nearestTo.Sub(pos).LengthManhattan()
				found = append(found, foundBlock{pos, distance})
				if !haveNearest || distance < nearestDistance {
					nearest, nearestDistance, haveNearest = pos, distance, true
				}
			})
		})
		if haveNearest {
			// Chunks are searched in layers, so a nearer block may still be in
			// the next layer or in a section further up or down.
			required := max(absDiff(chunkPos.X, f.startChunk.X), absDiff(chunkPos.Z, f.startChunk.Z),
				(absDiff(f.nearestTo.Y, nearest.Y)+15)/16) + 1
			if f.chunkIterator.Layer > required {
				break
			}
		}
	}
	slices.SortStableFunc(found, func(a, b foundBlock) int { return cmp.Compare(b.distance, a.distance) })
	f.queued = f.queued[:0]
	for _, b := range found {
		f.queued = append(f.queued, b.pos)
	}
	return f.pop()
}

func (f *FindBlocks) pop() (core.BlockPos, bool) {
	n := len(f.queued)
	if n == 0 {
		return core.BlockPos{}, false
	}
	pos := f.queued[n-1]
	f.queued = f.queued[:n-1]
	return pos, true
}

func FindBlocksInChunk(states BlockStates, chunkPos core.ChunkPos, chunk *Chunk, minY int32, found func(core.BlockPos)) {
	for sectionIndex := range chunk.Sections {
		section := &chunk.Sections[sectionIndex]
		if !section.States.MaybeHas(states.Contains) {
			continue
		}
		baseY := minY + int32(sectionIndex)*16
		for i := range 4096 {
			if !states.Contains(section.States.Get(i)) {
				continue
			}
			x, y, z := section.States.PosFromIndex(i)
			found(core.BlockPos{X: chunkPos.X*16 + int32(x), Y: baseY + int32(y), Z: chunkPos.Z*16 + int32(z)})
		}
	}
}
