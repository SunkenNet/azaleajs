package physics

import "azaleajs/internal/core"

// These are core's AABB clip functions, azalea's Aabb::clip and
// Aabb::clip_iterable, with each product rounded before it is added: Go may
// fuse a multiply and an add on arm64, which neither Rust nor Java does.

const noDirection core.Direction = -1

func clipAABB(lo, hi, from, to core.Vec3) (core.Vec3, bool) {
	t := 1.0
	delta := to.Sub(from)
	if clipDirection(lo, hi, from, &t, noDirection, delta) == noDirection {
		return core.Vec3{}, false
	}
	return along(from, delta, t), true
}

func clipBoxes(boxes []core.AABB, from, to core.Vec3, pos core.BlockPos) (core.BlockHitResult, bool) {
	t := 1.0
	dir := noDirection
	delta := to.Sub(from)
	offset := pos.Vec3()
	for _, box := range boxes {
		dir = clipDirection(box.Min.Add(offset), box.Max.Add(offset), from, &t, dir, delta)
	}
	if dir == noDirection {
		return core.BlockHitResult{}, false
	}
	return core.BlockHitResult{Location: along(from, delta, t), Direction: dir, BlockPos: pos}, true
}

func clipDirection(lo, hi, from core.Vec3, t *float64, dir core.Direction, delta core.Vec3) core.Direction {
	if delta.X > core.Epsilon {
		dir = clipPoint(t, dir, delta, lo.X, lo.Y, hi.Y, lo.Z, hi.Z, core.West, from)
	} else if delta.X < -core.Epsilon {
		dir = clipPoint(t, dir, delta, hi.X, lo.Y, hi.Y, lo.Z, hi.Z, core.East, from)
	}
	dy, fy := core.Vec3{X: delta.Y, Y: delta.Z, Z: delta.X}, core.Vec3{X: from.Y, Y: from.Z, Z: from.X}
	if delta.Y > core.Epsilon {
		dir = clipPoint(t, dir, dy, lo.Y, lo.Z, hi.Z, lo.X, hi.X, core.Down, fy)
	} else if delta.Y < -core.Epsilon {
		dir = clipPoint(t, dir, dy, hi.Y, lo.Z, hi.Z, lo.X, hi.X, core.Up, fy)
	}
	dz, fz := core.Vec3{X: delta.Z, Y: delta.X, Z: delta.Y}, core.Vec3{X: from.Z, Y: from.X, Z: from.Y}
	if delta.Z > core.Epsilon {
		dir = clipPoint(t, dir, dz, lo.Z, lo.X, hi.X, lo.Y, hi.Y, core.North, fz)
	} else if delta.Z < -core.Epsilon {
		dir = clipPoint(t, dir, dz, hi.Z, lo.X, hi.X, lo.Y, hi.Y, core.South, fz)
	}
	return dir
}

func clipPoint(t *float64, approach core.Direction, delta core.Vec3, begin, minX, maxX, minZ, maxZ float64, result core.Direction, start core.Vec3) core.Direction {
	d := (begin - start.X) / delta.X
	e := start.Y + float64(d*delta.Y)
	f := start.Z + float64(d*delta.Z)
	if 0 < d && d < *t && minX-core.Epsilon < e && e < maxX+core.Epsilon && minZ-core.Epsilon < f && f < maxZ+core.Epsilon {
		*t = d
		return result
	}
	return approach
}

// nearestDirection is core.Nearest: the direction whose normal points most
// along v, North when none does.
func nearestDirection(v core.Vec3) core.Direction {
	best, bestAmount := core.North, 0.0
	for _, d := range core.AllDirections {
		n := d.NormalVec3()
		amount := float64(n.X*v.X) + float64(n.Y*v.Y) + float64(n.Z*v.Z)
		if amount > bestAmount {
			best, bestAmount = d, amount
		}
	}
	return best
}
