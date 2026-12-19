package core

import "math"

// AABB is an axis-aligned bounding box.
type AABB struct{ Min, Max Vec3 }

// Contract moves the face on the side amount points to inward by amount.
func (b AABB) Contract(amount Vec3) AABB {
	lo, hi := b.Min, b.Max
	contractAxis(&lo.X, &hi.X, amount.X)
	contractAxis(&lo.Y, &hi.Y, amount.Y)
	contractAxis(&lo.Z, &hi.Z, amount.Z)
	return AABB{lo, hi}
}

func contractAxis(lo, hi *float64, amount float64) {
	if amount < 0 {
		*lo -= amount
	} else if amount > 0 {
		*hi -= amount
	}
}

// ExpandTowards stretches the box by other on the side it points to.
func (b AABB) ExpandTowards(other Vec3) AABB {
	lo, hi := b.Min, b.Max
	expandAxis(&lo.X, &hi.X, other.X)
	expandAxis(&lo.Y, &hi.Y, other.Y)
	expandAxis(&lo.Z, &hi.Z, other.Z)
	return AABB{lo, hi}
}

func expandAxis(lo, hi *float64, amount float64) {
	if amount < 0 {
		*lo += amount
	} else if amount > 0 {
		*hi += amount
	}
}

func (b AABB) Inflate(amount Vec3) AABB { return AABB{b.Min.Sub(amount), b.Max.Add(amount)} }

func (b AABB) InflateAll(amount float64) AABB { return b.Inflate(Vec3{amount, amount, amount}) }

func (b AABB) Deflate(amount Vec3) AABB { return b.Inflate(Vec3{-amount.X, -amount.Y, -amount.Z}) }

func (b AABB) DeflateAll(amount float64) AABB { return b.Deflate(Vec3{amount, amount, amount}) }

func (b AABB) Intersect(o AABB) AABB { return AABB{b.Min.Max(o.Min), b.Max.Min(o.Max)} }

func (b AABB) MinMax(o AABB) AABB { return AABB{b.Min.Min(o.Min), b.Max.Max(o.Max)} }

func (b AABB) Move(delta Vec3) AABB { return AABB{b.Min.Add(delta), b.Max.Add(delta)} }

func (b AABB) Intersects(o AABB) bool {
	return b.Min.X < o.Max.X && b.Max.X > o.Min.X &&
		b.Min.Y < o.Max.Y && b.Max.Y > o.Min.Y &&
		b.Min.Z < o.Max.Z && b.Max.Z > o.Min.Z
}

func (b AABB) IntersectsVec3(corner1, corner2 Vec3) bool {
	return b.Intersects(AABB{corner1.Min(corner2), corner1.Max(corner2)})
}

func (b AABB) Contains(p Vec3) bool {
	return p.X >= b.Min.X && p.X < b.Max.X &&
		p.Y >= b.Min.Y && p.Y < b.Max.Y &&
		p.Z >= b.Min.Z && p.Z < b.Max.Z
}

// Size is the mean of the three side lengths.
func (b AABB) Size() float64 {
	return (b.SizeAlong(AxisX) + b.SizeAlong(AxisY) + b.SizeAlong(AxisZ)) / 3
}

func (b AABB) SizeAlong(a Axis) float64 {
	return Choose(a, b.Max.X-b.Min.X, b.Max.Y-b.Min.Y, b.Max.Z-b.Min.Z)
}

func (b AABB) MinAlong(a Axis) float64 { return Choose(a, b.Min.X, b.Min.Y, b.Min.Z) }

func (b AABB) MaxAlong(a Axis) float64 { return Choose(a, b.Max.X, b.Max.Y, b.Max.Z) }

func (b AABB) HasNaN() bool {
	return math.IsNaN(b.Min.X) || math.IsNaN(b.Min.Y) || math.IsNaN(b.Min.Z) ||
		math.IsNaN(b.Max.X) || math.IsNaN(b.Max.Y) || math.IsNaN(b.Max.Z)
}

func (b AABB) Center() Vec3 {
	return Vec3{float64((b.Min.X + b.Max.X) / 2), float64((b.Min.Y + b.Max.Y) / 2), float64((b.Min.Z + b.Max.Z) / 2)}
}

// AABBOfSize is the box of the given size centred on center.
func AABBOfSize(center Vec3, dx, dy, dz float64) AABB {
	return AABB{
		Min: Vec3{center.X - float64(dx/2), center.Y - float64(dy/2), center.Z - float64(dz/2)},
		Max: Vec3{center.X + float64(dx/2), center.Y + float64(dy/2), center.Z + float64(dz/2)},
	}
}

// Clip is where the segment from from to to first enters the box.
func (b AABB) Clip(from, to Vec3) (Vec3, bool) {
	t := 1.0
	delta := to.Sub(from)
	if _, ok := clipDirection(b.Min, b.Max, from, &t, noDirection, delta); !ok {
		return Vec3{}, false
	}
	return from.Add(delta.Mul(t)), true
}

// ClipBoxes is where the segment from from to to first enters any of boxes,
// each offset by pos, as a hit on the block at pos.
func ClipBoxes(boxes []AABB, from, to Vec3, pos BlockPos) (BlockHitResult, bool) {
	t := 1.0
	dir := noDirection
	delta := to.Sub(from)
	offset := pos.Vec3()
	for _, box := range boxes {
		moved := box.Move(offset)
		dir, _ = clipDirection(moved.Min, moved.Max, from, &t, dir, delta)
	}
	if dir == noDirection {
		return BlockHitResult{}, false
	}
	return BlockHitResult{Location: from.Add(delta.Mul(t)), Direction: dir, BlockPos: pos}, true
}

const noDirection Direction = -1

func clipDirection(lo, hi, from Vec3, t *float64, dir Direction, delta Vec3) (Direction, bool) {
	if delta.X > Epsilon {
		dir = clipPoint(t, dir, delta, lo.X, lo.Y, hi.Y, lo.Z, hi.Z, West, from)
	} else if delta.X < -Epsilon {
		dir = clipPoint(t, dir, delta, hi.X, lo.Y, hi.Y, lo.Z, hi.Z, East, from)
	}
	if delta.Y > Epsilon {
		dir = clipPoint(t, dir, Vec3{delta.Y, delta.Z, delta.X}, lo.Y, lo.Z, hi.Z, lo.X, hi.X, Down, Vec3{from.Y, from.Z, from.X})
	} else if delta.Y < -Epsilon {
		dir = clipPoint(t, dir, Vec3{delta.Y, delta.Z, delta.X}, hi.Y, lo.Z, hi.Z, lo.X, hi.X, Up, Vec3{from.Y, from.Z, from.X})
	}
	if delta.Z > Epsilon {
		dir = clipPoint(t, dir, Vec3{delta.Z, delta.X, delta.Y}, lo.Z, lo.X, hi.X, lo.Y, hi.Y, North, Vec3{from.Z, from.X, from.Y})
	} else if delta.Z < -Epsilon {
		dir = clipPoint(t, dir, Vec3{delta.Z, delta.X, delta.Y}, hi.Z, lo.X, hi.X, lo.Y, hi.Y, South, Vec3{from.Z, from.X, from.Y})
	}
	return dir, dir != noDirection
}

func clipPoint(t *float64, approach Direction, delta Vec3, begin, minX, maxX, minZ, maxZ float64, result Direction, start Vec3) Direction {
	d := (begin - start.X) / delta.X
	e := start.Y + float64(d*delta.Y)
	f := start.Z + float64(d*delta.Z)
	if 0 < d && d < *t && minX-Epsilon < e && e < maxX+Epsilon && minZ-Epsilon < f && f < maxZ+Epsilon {
		*t = d
		return result
	}
	return approach
}

// CollidedAlongVector reports whether moving the box's centre by vector runs
// into any of boxes grown by half the box's size.
func (b AABB) CollidedAlongVector(vector Vec3, boxes []AABB) bool {
	center := b.Center()
	next := center.Add(vector)
	for _, box := range boxes {
		inflated := box.Inflate(Vec3{float64(b.SizeAlong(AxisX) * 0.5), float64(b.SizeAlong(AxisY) * 0.5), float64(b.SizeAlong(AxisZ) * 0.5)})
		if inflated.Contains(next) || inflated.Contains(center) {
			return true
		}
		if _, ok := inflated.Clip(center, next); ok {
			return true
		}
	}
	return false
}

// BetweenClosedAABB is every block position from the box's min corner to its
// max corner, both included.
func BetweenClosedAABB(b AABB) []BlockPos { return BetweenClosed(b.Min.BlockPos(), b.Max.BlockPos()) }

// BetweenClosed is every block position from lo to hi, both included, x
// varying fastest, then y, then z.
func BetweenClosed(lo, hi BlockPos) []BlockPos {
	if lo.X > hi.X || lo.Y > hi.Y || lo.Z > hi.Z {
		panic("BetweenClosed: lo must not exceed hi")
	}
	lx, ly, lz := hi.X-lo.X+1, hi.Y-lo.Y+1, hi.Z-lo.Z+1
	volume := lx * ly * lz
	out := make([]BlockPos, 0, max(volume, 0))
	for i := range volume {
		rest := i / lx
		out = append(out, BlockPos{lo.X + i%lx, lo.Y + rest%ly, lo.Z + rest/ly})
	}
	return out
}

// BlockHitResult is the result of a ray cast against blocks; Miss is set when
// nothing was hit, and BlockPos is then where the ray ended.
type BlockHitResult struct {
	Location    Vec3
	Miss        bool
	Direction   Direction
	BlockPos    BlockPos
	Inside      bool
	WorldBorder bool
}

// MissedBlockHit is a hit result for a ray that hit nothing.
func MissedBlockHit(location Vec3, d Direction) BlockHitResult {
	return BlockHitResult{Location: location, Miss: true, Direction: d, BlockPos: location.BlockPos()}
}

func (h BlockHitResult) WithDirection(d Direction) BlockHitResult {
	h.Direction = d
	return h
}

func (h BlockHitResult) WithPosition(p BlockPos) BlockHitResult {
	h.BlockPos = p
	return h
}
