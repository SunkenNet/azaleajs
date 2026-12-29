package physics

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/world"
)

// BlockShapeType picks which shape of a block a ray cast hits.
type BlockShapeType uint8

const (
	ShapeCollider BlockShapeType = iota
	ShapeOutline
	// ShapeVisual is the collision shape, as azalea has no visual shapes.
	ShapeVisual
	ShapeFallDamageResetting
)

// FluidPickType picks which fluids a ray cast hits.
type FluidPickType uint8

const (
	FluidPickNone FluidPickType = iota
	FluidPickSourceOnly
	FluidPickAny
	FluidPickWater
)

func (t FluidPickType) CanPick(f FluidState) bool {
	switch t {
	case FluidPickSourceOnly:
		return f.Amount == 8
	case FluidPickAny:
		return f.Kind != FluidEmpty
	case FluidPickWater:
		return f.Kind == FluidWater
	}
	return false
}

// ClipContext is a ray cast from From to To.
type ClipContext struct {
	From, To   core.Vec3
	BlockShape BlockShapeType
	FluidPick  FluidPickType
}

func (c ClipContext) blockShape(s block.State, pos core.BlockPos) *VoxelShape {
	switch c.BlockShape {
	case ShapeOutline:
		return OutlineShape(s, pos)
	case ShapeFallDamageResetting:
		if slices.Contains(tagFallDamageResetting, s.Block()) {
			return CollisionShape(s, pos)
		}
		return EmptyShape
	}
	return CollisionShape(s, pos)
}

func (c ClipContext) fluidShape(f FluidState, w *world.World, pos core.BlockPos) *VoxelShape {
	if c.FluidPick.CanPick(f) {
		return FluidShape(f, w, pos)
	}
	return EmptyShape
}

// Clip casts the ray through the world's blocks and returns the first hit,
// or a miss at To.
func Clip(w *world.World, c ClipContext) core.BlockHitResult {
	return TraverseBlocks(c.From, c.To, func(pos core.BlockPos) (core.BlockHitResult, bool) {
		state := blockStateAt(w, pos)
		fluid := FluidOf(state)
		blockHit, blockOK := c.blockShape(state, pos).Clip(c.From, c.To, pos)
		fluidHit, fluidOK := c.fluidShape(fluid, w, pos).Clip(c.From, c.To, pos)
		blockDistance, fluidDistance := math.MaxFloat64, math.MaxFloat64
		if blockOK {
			blockDistance = lengthSquared(c.From.Sub(blockHit.Location))
		}
		if fluidOK {
			fluidDistance = lengthSquared(c.From.Sub(fluidHit.Location))
		}
		if blockDistance <= fluidDistance {
			return blockHit, blockOK
		}
		return fluidHit, fluidOK
	}, func() core.BlockHitResult {
		return core.MissedBlockHit(c.To, nearestDirection(c.From.Sub(c.To)))
	})
}

func lerp(amount, a, b float64) float64 { return a + float64(amount*(b-a)) }

// TraverseBlocks walks the blocks the segment from from to to passes
// through, in order, until hit reports one; miss gives the result when none
// does.
func TraverseBlocks[T any](from, to core.Vec3, hit func(core.BlockPos) (T, bool), miss func() T) T {
	if from == to {
		return miss()
	}
	afterEnd := core.Vec3{X: lerp(-core.Epsilon, to.X, from.X), Y: lerp(-core.Epsilon, to.Y, from.Y), Z: lerp(-core.Epsilon, to.Z, from.Z)}
	beforeStart := core.Vec3{X: lerp(-core.Epsilon, from.X, to.X), Y: lerp(-core.Epsilon, from.Y, to.Y), Z: lerp(-core.Epsilon, from.Z, to.Z)}
	current := beforeStart.BlockPos()
	if r, ok := hit(current); ok {
		return r
	}
	vec := afterEnd.Sub(beforeStart)
	sign := core.Vec3{X: core.Sign(vec.X), Y: core.Sign(vec.Y), Z: core.Sign(vec.Z)}
	step := core.Vec3{X: traversalStep(sign.X, vec.X), Y: traversalStep(sign.Y, vec.Y), Z: traversalStep(sign.Z, vec.Z)}
	percentage := core.Vec3{
		X: float64(step.X * traversalStart(sign.X, beforeStart.X)),
		Y: float64(step.Y * traversalStart(sign.Y, beforeStart.Y)),
		Z: float64(step.Z * traversalStart(sign.Z, beforeStart.Z)),
	}
	for {
		if percentage.X > 1 && percentage.Y > 1 && percentage.Z > 1 {
			return miss()
		}
		if percentage.X < percentage.Y {
			if percentage.X < percentage.Z {
				current.X += int32(sign.X)
				percentage.X += step.X
			} else {
				current.Z += int32(sign.Z)
				percentage.Z += step.Z
			}
		} else if percentage.Y < percentage.Z {
			current.Y += int32(sign.Y)
			percentage.Y += step.Y
		} else {
			current.Z += int32(sign.Z)
			percentage.Z += step.Z
		}
		if r, ok := hit(current); ok {
			return r
		}
	}
}

// traversalStep is how far along a ray one block is on an axis where the
// ray moves by delta, in the direction of sign.
func traversalStep(sign, delta float64) float64 {
	if sign == 0 {
		return math.MaxFloat64
	}
	return sign / delta
}

// traversalStart is how far start is from the next block boundary in the
// direction of sign, in blocks.
func traversalStart(sign, start float64) float64 {
	if sign > 0 {
		return 1 - core.Fract(start)
	}
	return core.Fract(start)
}

// BoxTraverseBlocks is every block a box passes through moving from from to
// to. azalea returns a hash set; this sorts it by x, y, z so callers that
// stop at the first of something see the same block on every run.
func BoxTraverseBlocks(from, to core.Vec3, box core.AABB) []core.BlockPos {
	delta := to.Sub(from)
	traversed := core.BetweenClosedAABB(box)
	if lengthSquared(delta) < float64(float32(0.99999)*0.99999) {
		// Only the box's own blocks, which are distinct.
		slices.SortFunc(traversed, compareBlockPos)
		return traversed
	}
	set := make(map[core.BlockPos]struct{}, len(traversed))
	targetMin := box.Min
	AddCollisionsAlongTravel(set, targetMin.Sub(delta), targetMin, box)
	for _, p := range traversed {
		set[p] = struct{}{}
	}
	return slices.SortedFunc(maps.Keys(set), compareBlockPos)
}

func compareBlockPos(a, b core.BlockPos) int {
	if c := cmp.Compare(a.X, b.X); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Y, b.Y); c != 0 {
		return c
	}
	return cmp.Compare(a.Z, b.Z)
}

// AddCollisionsAlongTravel adds the blocks a box of box's size touches while
// its min corner moves from from to to.
func AddCollisionsAlongTravel(collisions map[core.BlockPos]struct{}, from, to core.Vec3, box core.AABB) {
	delta := to.Sub(from)
	minX, minY, minZ := floorI32(from.X), floorI32(from.Y), floorI32(from.Z)
	dirX, dirY, dirZ := core.SignAsInt(delta.X), core.SignAsInt(delta.Y), core.SignAsInt(delta.Z)
	stepX := traversalStep(float64(dirX), delta.X)
	stepY := traversalStep(float64(dirY), delta.Y)
	stepZ := traversalStep(float64(dirZ), delta.Z)
	curX := float64(stepX * traversalStart(float64(dirX), from.X))
	curY := float64(stepY * traversalStart(float64(dirY), from.Y))
	curZ := float64(stepZ * traversalStart(float64(dirZ), from.Z))
	steps := 0
	for curX <= 1 || curY <= 1 || curZ <= 1 {
		if curX < curY {
			if curX < curZ {
				minX += dirX
				curX += stepX
			} else {
				minZ += dirZ
				curZ += stepZ
			}
		} else if curY < curZ {
			minY += dirY
			curY += stepY
		} else {
			minZ += dirZ
			curZ += stepZ
		}
		if steps > 16 {
			break
		}
		steps++
		lo := core.Vec3{X: float64(minX), Y: float64(minY), Z: float64(minZ)}
		hi := core.Vec3{X: float64(minX + 1), Y: float64(minY + 1), Z: float64(minZ + 1)}
		at, ok := clipAABB(lo, hi, from, to)
		if !ok {
			continue
		}
		ix := clampF(at.X, float64(minX)+1.0e-5, float64(minX)+1-1.0e-5)
		iy := clampF(at.Y, float64(minY)+1.0e-5, float64(minY)+1-1.0e-5)
		iz := clampF(at.Z, float64(minZ)+1.0e-5, float64(minZ)+1-1.0e-5)
		maxX := floorI32(ix + box.SizeAlong(core.AxisX))
		maxY := floorI32(iy + box.SizeAlong(core.AxisY))
		maxZ := floorI32(iz + box.SizeAlong(core.AxisZ))
		for x := minX; x <= maxX; x++ {
			for y := minY; y <= maxY; y++ {
				for z := minZ; z <= maxZ; z++ {
					collisions[core.BlockPos{X: x, Y: y, Z: z}] = struct{}{}
				}
			}
		}
	}
}
