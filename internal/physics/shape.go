package physics

import (
	"math"
	"slices"

	"azaleajs/internal/core"
)

// VoxelShape is a discrete grid of cells placed at arbitrary coordinates
// along each axis. A cube shape spaces its cells evenly over the unit cube,
// an array shape lists its coordinates. Shapes are immutable once built.
type VoxelShape struct {
	cube       bool
	shape      DiscreteVoxelShape
	xs, ys, zs []float64
}

var (
	// BlockShape is the full unit cube.
	BlockShape = func() *VoxelShape {
		s := NewDiscreteVoxelShape(1, 1, 1)
		s.Fill(0, 0, 0)
		return newCubeShape(s)
	}()
	// EmptyShape has no cells.
	EmptyShape = newArrayShape(NewDiscreteVoxelShape(0, 0, 0), []float64{0}, []float64{0}, []float64{0})
)

func newArrayShape(s DiscreteVoxelShape, xs, ys, zs []float64) *VoxelShape {
	return &VoxelShape{shape: s, xs: xs, ys: ys, zs: zs}
}

func newCubeShape(s DiscreteVoxelShape) *VoxelShape {
	return &VoxelShape{cube: true, shape: s, xs: cubeCoords(s.xSize), ys: cubeCoords(s.ySize), zs: cubeCoords(s.zSize)}
}

func cubeCoords(size uint32) []float64 {
	out := make([]float64, size+1)
	for i := range out {
		out[i] = float64(i) / float64(size)
	}
	return out
}

// BoxShape is the shape of one box, kept on a 1, 2, 4 or 8 cell grid when
// its faces line up with one.
func BoxShape(minX, minY, minZ, maxX, maxY, maxZ float64) *VoxelShape {
	if maxX-minX < core.Epsilon && maxY-minY < core.Epsilon && maxZ-minZ < core.Epsilon {
		return EmptyShape
	}
	xBits, yBits, zBits := findBits(minX, maxX), findBits(minY, maxY), findBits(minZ, maxZ)
	if xBits < 0 || yBits < 0 || zBits < 0 {
		return newArrayShape(BlockShape.shape, []float64{minX, maxX}, []float64{minY, maxY}, []float64{minZ, maxZ})
	}
	if xBits == 0 && yBits == 0 && zBits == 0 {
		return BlockShape
	}
	xs, ys, zs := uint32(1)<<xBits, uint32(1)<<yBits, uint32(1)<<zBits
	s := DiscreteVoxelShapeWithFilledBounds(xs, ys, zs,
		core.Vec3i{X: roundI32(float64(minX * float64(xs))), Y: roundI32(float64(minY * float64(ys))), Z: roundI32(float64(minZ * float64(zs)))},
		core.Vec3i{X: roundI32(float64(maxX * float64(xs))), Y: roundI32(float64(maxY * float64(ys))), Z: roundI32(float64(maxZ * float64(zs)))},
	)
	return newCubeShape(s)
}

// AABBShape is BoxShape for a bounding box.
func AABBShape(b core.AABB) *VoxelShape {
	return BoxShape(b.Min.X, b.Min.Y, b.Min.Z, b.Max.X, b.Max.Y, b.Max.Z)
}

func findBits(lo, hi float64) int {
	if lo < -core.Epsilon || hi > 1+core.Epsilon {
		return -1
	}
	for bits := range 4 {
		shifted := float64(int(1) << bits)
		l, h := float64(lo*shifted), float64(hi*shifted)
		if math.Abs(l-math.Round(l)) < float64(core.Epsilon*shifted) && math.Abs(h-math.Round(h)) < float64(core.Epsilon*shifted) {
			return bits
		}
	}
	return -1
}

func (v *VoxelShape) Discrete() *DiscreteVoxelShape { return &v.shape }

// IsCube reports whether the shape spaces its cells evenly over the unit
// cube rather than listing its coordinates.
func (v *VoxelShape) IsCube() bool { return v.cube }

// Coords lists the cell boundaries along a. Do not modify it.
func (v *VoxelShape) Coords(a core.Axis) []float64 { return core.Choose(a, v.xs, v.ys, v.zs) }

func (v *VoxelShape) get(a core.Axis, i int) float64 { return v.Coords(a)[i] }

func (v *VoxelShape) IsEmpty() bool { return v.shape.IsEmpty() }

func (v *VoxelShape) Equal(o *VoxelShape) bool {
	return v == o || v.cube == o.cube && v.shape.equal(&o.shape) &&
		slices.Equal(v.xs, o.xs) && slices.Equal(v.ys, o.ys) && slices.Equal(v.zs, o.zs)
}

func (v *VoxelShape) min(a core.Axis) float64 {
	first := v.shape.FirstFull(a)
	if first >= int32(v.shape.Size(a)) {
		return math.Inf(1)
	}
	return v.get(a, int(first))
}

func (v *VoxelShape) max(a core.Axis) float64 {
	last := v.shape.LastFull(a)
	if last <= 0 {
		return math.Inf(-1)
	}
	return v.get(a, int(last))
}

// Move shifts the shape by delta.
func (v *VoxelShape) Move(delta core.Vec3) *VoxelShape {
	if v.shape.IsEmpty() {
		return EmptyShape
	}
	if len(v.xs) == 2 && len(v.ys) == 2 && len(v.zs) == 2 {
		// One box, as most blocks are: the shape and its coordinates are
		// one allocation.
		box := &struct {
			shape  VoxelShape
			coords [6]float64
		}{coords: [6]float64{
			v.xs[0] + delta.X, v.xs[1] + delta.X,
			v.ys[0] + delta.Y, v.ys[1] + delta.Y,
			v.zs[0] + delta.Z, v.zs[1] + delta.Z,
		}}
		box.shape = VoxelShape{shape: v.shape, xs: box.coords[0:2:2], ys: box.coords[2:4:4], zs: box.coords[4:6:6]}
		return &box.shape
	}
	nx, ny := len(v.xs), len(v.xs)+len(v.ys)
	coords := make([]float64, ny+len(v.zs))
	xs, ys, zs := coords[:nx:nx], coords[nx:ny:ny], coords[ny:]
	for i, c := range v.xs {
		xs[i] = c + delta.X
	}
	for i, c := range v.ys {
		ys[i] = c + delta.Y
	}
	for i, c := range v.zs {
		zs[i] = c + delta.Z
	}
	return newArrayShape(v.shape, xs, ys, zs)
}

// FindIndex is the cell along a that contains coord, -1 before the first.
func (v *VoxelShape) FindIndex(a core.Axis, coord float64) int32 {
	if v.cube {
		n := float64(v.shape.Size(a))
		return floorI32(clampF(float64(coord*n), -1, n))
	}
	upper := int32(v.shape.Size(a) + 1)
	return core.BinarySearch(0, upper, func(t int32) bool { return coord < v.get(a, int(t)) }) - 1
}

// Clip is where the segment from from to to enters the shape placed at pos.
func (v *VoxelShape) Clip(from, to core.Vec3, pos core.BlockPos) (core.BlockHitResult, bool) {
	if v.IsEmpty() {
		return core.BlockHitResult{}, false
	}
	vector := to.Sub(from)
	if lengthSquared(vector) < core.Epsilon {
		return core.BlockHitResult{}, false
	}
	start := core.Vec3{X: from.X + float64(vector.X*0.001), Y: from.Y + float64(vector.Y*0.001), Z: from.Z + float64(vector.Z*0.001)}
	if v.shape.IsFullWide(
		v.FindIndex(core.AxisX, start.X-float64(pos.X)),
		v.FindIndex(core.AxisY, start.Y-float64(pos.Y)),
		v.FindIndex(core.AxisZ, start.Z-float64(pos.Z)),
	) {
		return core.BlockHitResult{
			BlockPos:  pos,
			Direction: nearestDirection(vector).Opposite(),
			Location:  start,
			Inside:    true,
		}, true
	}
	return clipBoxes(v.ToAABBs(), from, to, pos)
}

// Collide is how far a box can move along a by movement before it runs
// into this shape.
func (v *VoxelShape) Collide(a core.Axis, box core.AABB, movement float64) float64 {
	return v.collideCycle(core.AxisCycleBetween(a, core.AxisX), box, movement)
}

func (v *VoxelShape) collideCycle(cycle core.AxisCycle, box core.AABB, movement float64) float64 {
	if v.shape.IsEmpty() {
		return movement
	}
	if math.Abs(movement) < core.Epsilon {
		return 0
	}
	inverse := cycle.Inverse()
	xAxis, yAxis, zAxis := inverse.Cycle(core.AxisX), inverse.Cycle(core.AxisY), inverse.Cycle(core.AxisZ)
	maxX, minX := box.MaxAlong(xAxis), box.MinAlong(xAxis)
	xMin := v.FindIndex(xAxis, minX+core.Epsilon)
	xMax := v.FindIndex(xAxis, maxX-core.Epsilon)
	yMin := max(0, v.FindIndex(yAxis, box.MinAlong(yAxis)+core.Epsilon))
	yMax := min(int32(v.shape.Size(yAxis)), v.FindIndex(yAxis, box.MaxAlong(yAxis)-core.Epsilon)+1)
	zMin := max(0, v.FindIndex(zAxis, box.MinAlong(zAxis)+core.Epsilon))
	zMax := min(int32(v.shape.Size(zAxis)), v.FindIndex(zAxis, box.MaxAlong(zAxis)-core.Epsilon)+1)
	if movement > 0 {
		for x := xMax + 1; x < int32(v.shape.Size(xAxis)); x++ {
			for y := yMin; y < yMax; y++ {
				for z := zMin; z < zMax; z++ {
					if v.shape.isFullWideAxisCycle(inverse, core.Vec3i{X: x, Y: y, Z: z}) {
						gap := v.get(xAxis, int(x)) - maxX
						if gap >= -core.Epsilon {
							movement = minF(movement, gap)
						}
						return movement
					}
				}
			}
		}
	} else if movement < 0 && xMin > 0 {
		for x := xMin - 1; x >= 0; x-- {
			for y := yMin; y < yMax; y++ {
				for z := zMin; z < zMax; z++ {
					if v.shape.isFullWideAxisCycle(inverse, core.Vec3i{X: x, Y: y, Z: z}) {
						gap := v.get(xAxis, int(x+1)) - minX
						if gap <= core.Epsilon {
							movement = maxF(movement, gap)
						}
						return movement
					}
				}
			}
		}
	}
	return movement
}

// ForAllBoxes calls consumer with the corners of each box of the shape.
func (v *VoxelShape) ForAllBoxes(consumer func(minX, minY, minZ, maxX, maxY, maxZ float64)) {
	v.shape.ForAllBoxes(func(x0, y0, z0, x1, y1, z1 uint32) {
		consumer(v.xs[x0], v.ys[y0], v.zs[z0], v.xs[x1], v.ys[y1], v.zs[z1])
	}, true)
}

func (v *VoxelShape) ToAABBs() []core.AABB {
	var out []core.AABB
	v.ForAllBoxes(func(minX, minY, minZ, maxX, maxY, maxZ float64) {
		out = append(out, core.AABB{Min: core.Vec3{X: minX, Y: minY, Z: minZ}, Max: core.Vec3{X: maxX, Y: maxY, Z: maxZ}})
	})
	return out
}

// Bounds is the box around every full cell. It panics for an empty shape.
func (v *VoxelShape) Bounds() core.AABB {
	if v.IsEmpty() {
		panic("Can't get bounds for empty shape")
	}
	return core.AABB{
		Min: core.Vec3{X: v.min(core.AxisX), Y: v.min(core.AxisY), Z: v.min(core.AxisZ)},
		Max: core.Vec3{X: v.max(core.AxisX), Y: v.max(core.AxisY), Z: v.max(core.AxisZ)},
	}
}

func (v *VoxelShape) optimize() *VoxelShape {
	out := EmptyShape
	v.ForAllBoxes(func(minX, minY, minZ, maxX, maxY, maxZ float64) {
		out = JoinUnoptimized(out, BoxShape(minX, minY, minZ, maxX, maxY, maxZ), OpOr)
	})
	return out
}

// Boolean operations for joining shapes, each named by the cells it keeps.
var (
	OpOr         = func(a, b bool) bool { return a || b }
	OpAnd        = func(a, b bool) bool { return a && b }
	OpOnlyFirst  = func(a, b bool) bool { return a && !b }
	OpOnlySecond = func(a, b bool) bool { return b && !a }
	OpNotSame    = func(a, b bool) bool { return a != b }
	OpFirst      = func(a, _ bool) bool { return a }
	OpSecond     = func(_, b bool) bool { return b }
)

// Or is the union of two shapes.
func Or(a, b *VoxelShape) *VoxelShape { return Join(a, b, OpOr) }

// Join combines two shapes cell by cell and simplifies the result.
func Join(a, b *VoxelShape, op func(bool, bool) bool) *VoxelShape {
	return JoinUnoptimized(a, b, op).optimize()
}

// JoinUnoptimized combines two shapes cell by cell over the union of their
// coordinates. op must be false for two empty cells.
func JoinUnoptimized(a, b *VoxelShape, op func(bool, bool) bool) *VoxelShape {
	if op(false, false) {
		panic("Illegal operation")
	}
	opTrueFalse, opFalseTrue := op(true, false), op(false, true)
	if a.IsEmpty() {
		if opFalseTrue {
			return b
		}
		return EmptyShape
	}
	if b.IsEmpty() {
		if opTrueFalse {
			return a
		}
		return EmptyShape
	}
	mx := createIndexMerger(a.xs, b.xs, opTrueFalse, opFalseTrue)
	my := createIndexMerger(a.ys, b.ys, opTrueFalse, opFalseTrue)
	mz := createIndexMerger(a.zs, b.zs, opTrueFalse, opFalseTrue)
	joined := joinDiscrete(&a.shape, &b.shape, mx, my, mz, op)
	return newArrayShape(joined, mx.list(), my.list(), mz.list())
}

// MatchesAnywhere reports whether op holds for any pair of cells of the two
// shapes; vanilla's joinIsNotEmpty.
func MatchesAnywhere(a, b *VoxelShape, op func(bool, bool) bool) bool {
	aEmpty, bEmpty := a.IsEmpty(), b.IsEmpty()
	if aEmpty || bEmpty {
		return op(!aEmpty, !bEmpty)
	}
	if a.Equal(b) {
		return op(true, true)
	}
	opTrueFalse, opFalseTrue := op(true, false), op(false, true)
	for _, axis := range [3]core.Axis{core.AxisX, core.AxisY, core.AxisZ} {
		if a.max(axis) < b.min(axis)-core.Epsilon || b.max(axis) < a.min(axis)-core.Epsilon {
			return opTrueFalse || opFalseTrue
		}
	}
	mx := createIndexMerger(a.xs, b.xs, opTrueFalse, opFalseTrue)
	my := createIndexMerger(a.ys, b.ys, opTrueFalse, opFalseTrue)
	mz := createIndexMerger(a.zs, b.zs, opTrueFalse, opFalseTrue)
	return !mx.forMergedIndexes(func(x, x2, _ int32) bool {
		return my.forMergedIndexes(func(y, y2, _ int32) bool {
			return mz.forMergedIndexes(func(z, z2, _ int32) bool {
				return !op(a.shape.IsFullWide(x, y, z), b.shape.IsFullWide(x2, y2, z2))
			})
		})
	})
}

// CollideShapes is how far a box can move along a by movement before it
// runs into any of shapes.
func CollideShapes(a core.Axis, box core.AABB, shapes []*VoxelShape, movement float64) float64 {
	for _, s := range shapes {
		if math.Abs(movement) < core.Epsilon {
			return 0
		}
		movement = s.Collide(a, box, movement)
	}
	return movement
}
