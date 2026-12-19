package physics

import (
	"slices"

	"azaleajs/internal/core"
)

// DiscreteVoxelShape is a grid of full and empty cells: azalea's
// BitSetDiscreteVoxelShape, the only kind of discrete shape it has.
type DiscreteVoxelShape struct {
	xSize, ySize, zSize uint32
	storage             core.BitSet
	min, max            core.Vec3i
}

// NewDiscreteVoxelShape is an empty grid of the given size. Its first-full
// corner starts at z on every axis, as azalea's constructor sets it.
func NewDiscreteVoxelShape(x, y, z uint32) DiscreteVoxelShape {
	return DiscreteVoxelShape{
		xSize:   x,
		ySize:   y,
		zSize:   z,
		storage: core.NewBitSet(int(x * y * z)),
		min:     core.Vec3i{X: int32(z), Y: int32(z), Z: int32(z)},
	}
}

// DiscreteVoxelShapeWithFilledBounds fills the cells from min up to max
// and takes them as its bounds.
func DiscreteVoxelShapeWithFilledBounds(xSize, ySize, zSize uint32, min, max core.Vec3i) DiscreteVoxelShape {
	s := NewDiscreteVoxelShape(xSize, ySize, zSize)
	s.min = min
	s.max = max
	for x := min.X; x < max.X; x++ {
		for y := min.Y; y < max.Y; y++ {
			for z := min.Z; z < max.Z; z++ {
				s.fillUpdateBounds(uint32(x), uint32(y), uint32(z), false)
			}
		}
	}
	return s
}

func (s *DiscreteVoxelShape) fillUpdateBounds(x, y, z uint32, update bool) {
	s.storage.Set(s.index(x, y, z))
	if update {
		s.min = minVec3i(s.min, core.Vec3i{X: int32(x), Y: int32(y), Z: int32(z)})
		s.max = maxVec3i(s.max, core.Vec3i{X: int32(x + 1), Y: int32(y + 1), Z: int32(z + 1)})
	}
}

func (s *DiscreteVoxelShape) Fill(x, y, z uint32) { s.fillUpdateBounds(x, y, z, true) }

func minVec3i(a, b core.Vec3i) core.Vec3i {
	return core.Vec3i{X: min(a.X, b.X), Y: min(a.Y, b.Y), Z: min(a.Z, b.Z)}
}

func maxVec3i(a, b core.Vec3i) core.Vec3i {
	return core.Vec3i{X: max(a.X, b.X), Y: max(a.Y, b.Y), Z: max(a.Z, b.Z)}
}

func indexFromSize(x, y, z, ySize, zSize uint32) int { return int((x*ySize+y)*zSize + z) }

func (s *DiscreteVoxelShape) index(x, y, z uint32) int {
	return indexFromSize(x, y, z, s.ySize, s.zSize)
}

func (s *DiscreteVoxelShape) Size(a core.Axis) uint32 {
	return core.Choose(a, s.xSize, s.ySize, s.zSize)
}

func (s *DiscreteVoxelShape) FirstFull(a core.Axis) int32 {
	return core.Choose(a, s.min.X, s.min.Y, s.min.Z)
}

func (s *DiscreteVoxelShape) LastFull(a core.Axis) int32 {
	return core.Choose(a, s.max.X, s.max.Y, s.max.Z)
}

func (s *DiscreteVoxelShape) IsEmpty() bool {
	return s.FirstFull(core.AxisX) >= s.LastFull(core.AxisX) ||
		s.FirstFull(core.AxisY) >= s.LastFull(core.AxisY) ||
		s.FirstFull(core.AxisZ) >= s.LastFull(core.AxisZ)
}

func (s *DiscreteVoxelShape) IsFull(x, y, z uint32) bool {
	v, _ := s.storage.Get(s.index(x, y, z))
	return v
}

func (s *DiscreteVoxelShape) isFullWideU(x, y, z uint32) bool {
	return x < s.xSize && y < s.ySize && z < s.zSize && s.IsFull(x, y, z)
}

// IsFullWide is IsFull that is false outside the grid.
func (s *DiscreteVoxelShape) IsFullWide(x, y, z int32) bool {
	if x < 0 || y < 0 || z < 0 {
		return false
	}
	return s.isFullWideU(uint32(x), uint32(y), uint32(z))
}

func (s *DiscreteVoxelShape) isFullWideAxisCycle(c core.AxisCycle, pos core.Vec3i) bool {
	return s.IsFullWide(c.CycleXYZ(pos, core.AxisX), c.CycleXYZ(pos, core.AxisY), c.CycleXYZ(pos, core.AxisZ))
}

func (s DiscreteVoxelShape) clone() DiscreteVoxelShape {
	s.storage = s.storage.Clone()
	return s
}

func (s *DiscreteVoxelShape) equal(o *DiscreteVoxelShape) bool {
	return s.xSize == o.xSize && s.ySize == o.ySize && s.zSize == o.zSize &&
		s.min == o.min && s.max == o.max && slices.Equal(s.storage.Words(), o.storage.Words())
}

func joinDiscrete(a, b *DiscreteVoxelShape, mx, my, mz *indexMerger, op func(bool, bool) bool) DiscreteVoxelShape {
	out := NewDiscreteVoxelShape(uint32(mx.size()-1), uint32(my.size()-1), uint32(mz.size()-1))
	bounds := [6]int32{2147483647, 2147483647, 2147483647, -2147483648, -2147483648, -2147483648}
	mx.forMergedIndexes(func(x1, x2, x3 int32) bool {
		anyX := false
		my.forMergedIndexes(func(y1, y2, y3 int32) bool {
			anyY := false
			mz.forMergedIndexes(func(z1, z2, z3 int32) bool {
				if op(a.IsFullWide(x1, y1, z1), b.IsFullWide(x2, y2, z2)) {
					out.storage.Set(out.index(uint32(x3), uint32(y3), uint32(z3)))
					bounds[2] = min(bounds[2], z3)
					bounds[5] = max(bounds[5], z3)
					anyY = true
				}
				return true
			})
			if anyY {
				bounds[1] = min(bounds[1], y3)
				bounds[4] = max(bounds[4], y3)
				anyX = true
			}
			return true
		})
		if anyX {
			bounds[0] = min(bounds[0], x3)
			bounds[3] = max(bounds[3], x3)
		}
		return true
	})
	out.min = core.Vec3i{X: bounds[0], Y: bounds[1], Z: bounds[2]}
	out.max = core.Vec3i{X: bounds[3] + 1, Y: bounds[4] + 1, Z: bounds[5] + 1}
	return out
}

// ForAllBoxes calls consumer with the cell bounds of each box in a greedy
// decomposition of the full cells, merging along z, then x, then y when
// merge is set.
func (s *DiscreteVoxelShape) ForAllBoxes(consumer func(minX, minY, minZ, maxX, maxY, maxZ uint32), merge bool) {
	work := s.clone()
	for y := range work.ySize {
		for x := range work.xSize {
			start, open := uint32(0), false
			for z := uint32(0); z <= work.zSize; z++ {
				if work.isFullWideU(x, y, z) {
					if merge {
						if !open {
							start, open = z, true
						}
					} else {
						consumer(x, y, z, x+1, y+1, z+1)
					}
					continue
				}
				if !open {
					continue
				}
				endX, endY := x, y
				work.clearZStrip(start, z, x, y)
				for work.isZStripFull(start, z, endX+1, y) {
					work.clearZStrip(start, z, endX+1, y)
					endX++
				}
				for work.isXZRectangleFull(x, endX+1, start, z, endY+1) {
					for cx := x; cx <= endX; cx++ {
						work.clearZStrip(start, z, cx, endY+1)
					}
					endY++
				}
				consumer(x, y, start, endX+1, endY+1, z)
				open = false
			}
		}
	}
}

func (s *DiscreteVoxelShape) isZStripFull(zFrom, zTo, x, y uint32) bool {
	if x < s.xSize && y < s.ySize {
		return s.storage.NextClearBit(s.index(x, y, zFrom)) >= s.index(x, y, zTo)
	}
	return false
}

func (s *DiscreteVoxelShape) isXZRectangleFull(xFrom, xTo, zFrom, zTo, y uint32) bool {
	for x := xFrom; x < xTo; x++ {
		if !s.isZStripFull(zFrom, zTo, x, y) {
			return false
		}
	}
	return true
}

func (s *DiscreteVoxelShape) clearZStrip(zFrom, zTo, x, y uint32) {
	s.storage.Clear(s.index(x, y, zFrom), s.index(x, y, zTo))
}
