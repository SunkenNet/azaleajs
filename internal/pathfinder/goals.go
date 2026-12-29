package pathfinder

import (
	"math"
	"slices"

	"azaleajs/internal/core"
	"azaleajs/internal/physics"
	"azaleajs/internal/world"
)

// Goal is what a search looks for: Success at the goal, and Heuristic an
// estimate in ticks of the cost to reach it.
type Goal interface {
	Heuristic(n core.BlockPos) float32
	Success(n core.BlockPos) bool
}

var sqrt2 = float32(math.Sqrt2)

func xzHeuristic(dx, dz float32) float32 {
	x := math.Float32bits(dx) &^ (1 << 31)
	z := math.Float32bits(dz) &^ (1 << 31)
	// Magnitudes are nonnegative, so their float bits sort as unsigned
	// integers. The shorter axis gives the number of diagonal steps.
	diagonal := math.Float32frombits(min(x, z))
	straight := abs32f(math.Float32frombits(x) - math.Float32frombits(z))
	return float32((float32(diagonal*sqrt2) + straight) * CostHeuristic)
}

func abs32f(v float32) float32 { return math.Float32frombits(math.Float32bits(v) &^ (1 << 31)) }

func yHeuristic(dy float32) float32 {
	switch {
	case dy > 0:
		if BaritoneCompat {
			// an overestimate
			return float32(JumpOneBlockCost * dy)
		}
		// forward and up is the main way to ascend; the sprint cost cancels
		// what the xz heuristic should have added
		return float32((max(JumpOneBlockCost, WalkOneBlockCost) + JumpPenalty - SprintOneBlockCost) * dy)
	case dy < 0:
		// also an overestimate, from Baritone, but fixing it costs speed
		return float32(float32(FallNBlocksCost[2]/2) * -dy)
	}
	return 0
}

// BlockPosGoal is standing in a block. From an entity position, move up
// half a block first so a non-full block such as farmland is not mined.
type BlockPosGoal struct{ Pos core.BlockPos }

func (g BlockPosGoal) Heuristic(n core.BlockPos) float32 {
	dx := float32(g.Pos.X - n.X)
	dy := float32(g.Pos.Y - n.Y)
	dz := float32(g.Pos.Z - n.Z)
	return xzHeuristic(dx, dz) + yHeuristic(dy)
}

func (g BlockPosGoal) Success(n core.BlockPos) bool { return n == g.Pos }

func (g BlockPosGoal) Within(h float32) Box { return around(g.Pos, h, 0) }

func (g BlockPosGoal) Floor(n core.BlockPos) float32 {
	return g.Heuristic(n) - float32(fallOverestimate*float32(max(n.Y-g.Pos.Y, 0)))
}

// fallOverestimate is how much more yHeuristic counts for each block down
// than the cheapest way down costs, which is dropping three blocks at once.
var fallOverestimate = float32(FallNBlocksCost[2]/2) - (WalkOffBlockCost+FallNBlocksCost[3]-CostHeuristic)/3 + 0.001

// around holds the positions up to radius blocks from center, and those
// whose heuristic to it is below h.
func around(center core.BlockPos, h, radius float32) Box {
	reach := func(perBlock float32) int32 {
		if blocks := max(h/perBlock, radius); blocks < 1<<24 {
			return int32(math.Ceil(float64(blocks))) + 1
		}
		return 1 << 24 // farther than any search, and no overflow
	}
	flat, up, down := reach(CostHeuristic), reach(yHeuristic(-1)), reach(yHeuristic(1))
	return Box{
		Lo: core.BlockPos{X: center.X - flat, Y: center.Y - down, Z: center.Z - flat},
		Hi: core.BlockPos{X: center.X + flat, Y: center.Y + up, Z: center.Z + flat},
	}
}

// XZGoal is reaching a column at any height.
type XZGoal struct{ X, Z int32 }

func (g XZGoal) Heuristic(n core.BlockPos) float32 {
	return xzHeuristic(float32(g.X-n.X), float32(g.Z-n.Z))
}

func (g XZGoal) Success(n core.BlockPos) bool { return n.X == g.X && n.Z == g.Z }

func (g XZGoal) Within(h float32) Box {
	box := around(core.BlockPos{X: g.X, Z: g.Z}, h, 0)
	box.Lo.Y, box.Hi.Y = math.MinInt32, math.MaxInt32
	return box
}

func (g XZGoal) Floor(n core.BlockPos) float32 { return g.Heuristic(n) }

// YGoal is reaching a height.
type YGoal struct{ Y int32 }

func (g YGoal) Heuristic(n core.BlockPos) float32 { return yHeuristic(float32(g.Y - n.Y)) }

func (g YGoal) Success(n core.BlockPos) bool { return n.Y == g.Y }

// RadiusGoal is getting within Radius of Pos.
type RadiusGoal struct {
	Pos    core.Vec3
	Radius float32
}

func (g RadiusGoal) Heuristic(n core.BlockPos) float32 {
	c := n.Center()
	dx := float32(g.Pos.X - c.X)
	dy := float32(g.Pos.Y - c.Y)
	dz := float32(g.Pos.Z - c.Z)
	return xzHeuristic(dx, dz) + yHeuristic(dy)
}

func (g RadiusGoal) Success(n core.BlockPos) bool {
	c := n.Center()
	dx := float32(g.Pos.X - c.X)
	dy := float32(g.Pos.Y - c.Y)
	dz := float32(g.Pos.Z - c.Z)
	return float32(dx*dx)+float32(dy*dy)+float32(dz*dz) <= float32(g.Radius*g.Radius)
}

func (g RadiusGoal) Within(h float32) Box { return around(g.Pos.BlockPos(), h, g.Radius) }

func (g RadiusGoal) Floor(n core.BlockPos) float32 {
	return g.Heuristic(n) - float32(fallOverestimate*max(float32(n.Center().Y-g.Pos.Y), 0))
}

// OrGoals is whichever of the goals is closest.
type OrGoals []Goal

func (g OrGoals) Heuristic(n core.BlockPos) float32 {
	best := float32(math.Inf(1))
	for i, goal := range g {
		if h := goal.Heuristic(n); i == 0 || h < best {
			best = h
		}
	}
	return best
}

func (g OrGoals) Success(n core.BlockPos) bool {
	return slices.ContainsFunc(g, func(goal Goal) bool { return goal.Success(n) })
}

// AndGoal is reaching both goals at once.
type AndGoal struct{ A, B Goal }

func (g AndGoal) Heuristic(n core.BlockPos) float32 {
	return maxF32(g.A.Heuristic(n), g.B.Heuristic(n))
}

func (g AndGoal) Success(n core.BlockPos) bool { return g.A.Success(n) && g.B.Success(n) }

// maxF32 is f32::max, which ignores a NaN operand.
func maxF32(a, b float32) float32 {
	switch {
	case a != a:
		return b
	case b != b:
		return a
	case b > a:
		return b
	}
	return a
}

// ReachBlockPosGoal is standing where a block can be reached: next to it,
// or close enough to see it within Distance.
type ReachBlockPosGoal struct {
	Pos      core.BlockPos
	Distance float64
	World    *world.World

	maxCheckDistance int32
}

func NewReachBlockPosGoalWithDistance(pos core.BlockPos, distance float64, w *world.World) ReachBlockPosGoal {
	return ReachBlockPosGoal{Pos: pos, Distance: distance, World: w, maxCheckDistance: int32(math.Ceil(distance + 2))}
}

func (g ReachBlockPosGoal) Heuristic(n core.BlockPos) float32 {
	return BlockPosGoal{g.Pos}.Heuristic(n)
}

func (g ReachBlockPosGoal) Success(n core.BlockPos) bool {
	head := n.Up(1)
	// with the head in or next to the block it is reachable, by mining if
	// nothing else
	if head == g.Pos || head.North(1) == g.Pos || head.South(1) == g.Pos || head.East(1) == g.Pos ||
		head.West(1) == g.Pos || head.Up(1) == g.Pos || head.Down(1) == g.Pos {
		return true
	}
	if g.Pos.DistanceSquaredTo(n) > g.maxCheckDistance*g.maxCheckDistance {
		return false
	}
	eye := n.CenterBottom().Up(1.62)
	look := DirectionLookingAt(eye, g.Pos.Center())
	return PickBlock(look, eye, g.World, g.Distance).BlockPos == g.Pos
}

// DirectionLookingAt is the look direction from current towards target.
func DirectionLookingAt(current, target core.Vec3) core.LookDirection {
	delta := target.Sub(current)
	yRot := float64((math.Pi - core.PortableAtan2(-delta.X, -delta.Z)) * (180.0 / math.Pi))
	ground := math.Sqrt(float64(delta.X*delta.X) + float64(delta.Z*delta.Z))
	xRot := float64(core.PortableAtan2(delta.Y, ground) * -(180.0 / math.Pi))
	return core.NewLookDirection(float32(yRot), float32(xRot))
}

// PickBlock is the block hit looking from eye along look, by outline
// shapes and ignoring fluids, within pickRange.
func PickBlock(look core.LookDirection, eye core.Vec3, w *world.World, pickRange float64) core.BlockHitResult {
	end := eye.Add(physics.ViewVector(look).Mul(pickRange))
	return physics.Clip(w, physics.ClipContext{From: eye, To: end, BlockShape: physics.ShapeOutline, FluidPick: physics.FluidPickNone})
}
