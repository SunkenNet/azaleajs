package world

import (
	"iter"

	"azaleajs/internal/core"
)

type BlockIterator struct {
	start       core.BlockPos
	pos         core.BlockPos
	maxDistance uint32
	apothem     uint32
	left, right int32
}

func NewBlockIterator(start core.BlockPos, maxDistance uint32) *BlockIterator {
	return &BlockIterator{
		start:       start,
		maxDistance: maxDistance,
		pos:         core.BlockPos{X: -1, Y: -1, Z: -1},
		apothem:     1,
		left:        1,
		right:       2,
	}
}

func abs(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func (it *BlockIterator) Next() (core.BlockPos, bool) {
	if it.apothem > it.maxDistance {
		return core.BlockPos{}, false
	}
	it.right--
	if it.right < 0 {
		it.left--
		if it.left < 0 {
			it.pos.Z += 2
			if it.pos.Z > 1 {
				it.pos.Y += 2
				if it.pos.Y > 1 {
					it.pos.X += 2
					if it.pos.X > 1 {
						it.apothem++
						it.pos.X = -1
					}
					it.pos.Y = -1
				}
				it.pos.Z = -1
			}
			it.left = int32(it.apothem)
		}
		it.right = it.left
	}
	x := it.pos.X * it.right
	y := it.pos.Y * (int32(it.apothem) - it.left)
	z := it.pos.Z * (int32(it.apothem) - (abs(x) + abs(y)))
	return core.BlockPos{X: x, Y: y, Z: z}.Add(it.start), true
}

func (it *BlockIterator) All() iter.Seq[core.BlockPos] { return seq(it.Next) }

// SquareChunkIterator spirals outward over chunks. It yields start plus the
// current direction rather than the spiral position, a quirk azalea has that
// this keeps.
type SquareChunkIterator struct {
	start          core.ChunkPos
	dir            core.ChunkPos
	pos            core.ChunkPos
	numberOfPoints uint32
	segmentLen     uint32
	segmentPassed  uint32
	currentIter    uint32
}

func NewSquareChunkIterator(start core.ChunkPos, maxDistance uint32) *SquareChunkIterator {
	return &SquareChunkIterator{
		start:          start,
		numberOfPoints: squarePoints(maxDistance),
		dir:            core.ChunkPos{X: 1},
		segmentLen:     1,
	}
}

func squarePoints(maxDistance uint32) uint32 {
	side := maxDistance*2 - 1
	return side * side
}

func (it *SquareChunkIterator) SetMaxDistance(maxDistance uint32) {
	it.numberOfPoints = squarePoints(maxDistance)
}

func (it *SquareChunkIterator) Next() (core.ChunkPos, bool) {
	if it.currentIter > it.numberOfPoints {
		return core.ChunkPos{}, false
	}
	output := it.start.Add(it.dir)
	it.pos.X += it.dir.X
	it.pos.Z += it.dir.Z
	it.segmentPassed++
	if it.segmentPassed == it.segmentLen {
		it.segmentPassed = 0
		it.dir.X, it.dir.Z = -it.dir.Z, it.dir.X
		if it.dir.Z == 0 {
			it.segmentLen++
		}
	}
	it.currentIter++
	return output, true
}

func (it *SquareChunkIterator) All() iter.Seq[core.ChunkPos] { return seq(it.Next) }

type ChunkIterator struct {
	Start       core.ChunkPos
	Pos         core.ChunkPos
	MaxDistance uint32
	Layer       uint32
	Leg         int32
}

func NewChunkIterator(start core.ChunkPos, maxDistance uint32) *ChunkIterator {
	return &ChunkIterator{
		MaxDistance: maxDistance,
		Start:       start,
		Pos:         core.ChunkPos{X: 2, Z: -1},
		Layer:       1,
		Leg:         -1,
	}
}

func (it *ChunkIterator) Next() (core.ChunkPos, bool) {
	if it.Layer == it.MaxDistance {
		return core.ChunkPos{}, false
	}
	switch it.Leg {
	case -1:
		it.Leg = 0
		return it.Start, true
	case 0:
		if it.MaxDistance == 1 {
			return core.ChunkPos{}, false
		}
		it.Pos.X--
		it.Pos.Z++
		if it.Pos.X == 0 {
			it.Leg = 1
		}
	case 1:
		it.Pos.X--
		it.Pos.Z--
		if it.Pos.Z == 0 {
			it.Leg = 2
		}
	case 2:
		it.Pos.X++
		it.Pos.Z--
		if it.Pos.X == 0 {
			it.Leg = 3
		}
	case 3:
		it.Pos.X++
		it.Pos.Z++
		if it.Pos.Z == 0 {
			it.Pos.X++
			it.Leg = 0
			it.Layer++
			if it.Layer == it.MaxDistance {
				return core.ChunkPos{}, false
			}
		}
	}
	return it.Start.Add(it.Pos), true
}

func (it *ChunkIterator) All() iter.Seq[core.ChunkPos] { return seq(it.Next) }

func seq[T any](next func() (T, bool)) iter.Seq[T] {
	return func(yield func(T) bool) {
		for {
			v, ok := next()
			if !ok || !yield(v) {
				return
			}
		}
	}
}
