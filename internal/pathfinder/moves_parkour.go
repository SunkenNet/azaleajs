package pathfinder

import (
	"math"

	"azaleajs/internal/core"
	"azaleajs/internal/physics"
)

var MoveParkour = &Move{Name: "parkour", Execute: executeParkourMove, IsReached: ParkourIsReached}

// ParkourMove is jumping over gaps of one to three blocks.
func ParkourMove(ctx *MovesCtx, node RelBlockPos) {
	// parkour only from solid blocks, not just standable ones like slabs
	if !ctx.World.IsBlockSolid(node.Down(1)) {
		return
	}
	// Check each gap floor once, in the same order as before. Even when
	// a landing fails, a longer jump can still work in that direction.
	dirs := parkourForward1Move(ctx, node)
	if dirs != 0 {
		dirs = parkourGapMove(ctx, node, 2, dirs)
		if dirs != 0 {
			parkourGapMove(ctx, node, 3, dirs)
		}
	}
}

func parkourForward1Move(ctx *MovesCtx, pos RelBlockPos) uint8 {
	var dirs uint8
	w := ctx.World
	for d, dir := range cardinals {
		gap := RelBlockPos{X: dir.x, Z: dir.z}
		offset := RelBlockPos{X: dir.x * 2, Z: dir.z * 2}

		// only where we have to jump
		if w.IsBlockStandable(pos.Add(gap).Down(1)) {
			continue
		}
		dirs |= 1 << d
		if !w.IsPassable(pos.Add(gap)) {
			continue
		}

		var ascend int32
		switch {
		case w.IsStandable(pos.Add(offset.Up(1))):
			ascend = 1
		case w.IsStandable(pos.Add(offset)):
			// no fall cost: there is mostly no waiting for the fall
			ascend = 0
		default:
			continue
		}

		// room to jump, nothing above us and nothing above the target
		if !w.IsBlockPassable(pos.Add(gap).Up(2)) {
			continue
		}
		if !w.IsBlockPassable(pos.Up(2)) {
			continue
		}
		if !w.IsBlockPassable(pos.Add(offset).Up(2)) {
			continue
		}
		cost := JumpPenalty + float32(WalkOneBlockCost*2)
		ctx.push(pos.Add(offset.Up(ascend)), MoveParkour, cost)
	}
	return dirs
}

// parkourGapMove jumps two or three blocks: two walking, landing a block
// up, level or a block down, three sprinting and landing level.
func parkourGapMove(ctx *MovesCtx, pos RelBlockPos, gaps int16, dirs uint8) uint8 {
	w := ctx.World
next:
	for d, dir := range cardinals {
		if dirs&(1<<d) == 0 {
			continue
		}
		step := RelBlockPos{X: dir.x, Z: dir.z}
		if w.IsBlockStandable(pos.Add(step.Mul(gaps)).Down(1)) {
			dirs &^= 1 << d
			continue
		}
		offset := step.Mul(gaps + 1)
		var cost float32
		var ascend int32
		if gaps == 3 {
			if !w.IsStandable(pos.Add(offset)) {
				continue
			}
			cost = JumpPenalty + float32(SprintOneBlockCost*4)
		} else {
			cost = JumpPenalty + float32(WalkOneBlockCost*3)
			switch {
			case w.IsStandable(pos.Add(offset.Up(1))):
				ascend = 1
			case w.IsStandable(pos.Add(offset)):
				ascend = 0
			case w.IsStandable(pos.Add(offset.Down(1))):
				// the one parkour move that waits for the fall
				cost += float32(FallNBlocksCost[2] / 2)
				ascend = -1
			default:
				continue
			}
		}

		for i := int16(1); i <= gaps; i++ {
			gap := pos.Add(step.Mul(i))
			if !w.IsPassable(gap) || !w.IsBlockPassable(gap.Up(2)) {
				continue next
			}
		}
		if !w.IsBlockPassable(pos.Up(2)) || !w.IsBlockPassable(pos.Add(offset).Up(2)) {
			continue
		}
		ctx.push(pos.Add(offset.Up(ascend)), MoveParkour, cost)
	}
	return dirs
}

func executeParkourMove(ctx *ExecuteCtx) {
	position, target, start := ctx.Position, ctx.Target, ctx.Start

	startCenter := start.Center()
	targetCenter := target.Center()

	delta := target.Sub(start)
	jumpDistance := max(abs32(delta.X), abs32(delta.Z))
	ascend := target.Y - start.Y

	if jumpDistance >= 4 || (ascend > 0 && jumpDistance >= 3) {
		// a three-block gap, or a two-block gap going up
		ctx.Sprint(physics.SprintForward)
	} else {
		ctx.Walk(physics.WalkForward)
	}

	dir := core.BlockPos{X: clamp32(target.X-start.X, -1, 1), Z: clamp32(target.Z-start.Z, -1, 1)}
	jumpAt := start.Add(dir)

	atStartBlock := PlayerPosToBlockPos(position) == start
	atJumpBlock := PlayerPosToBlockPos(position) == jumpAt

	requiredDistanceFromCenter := 0.0
	if jumpDistance > 2 {
		requiredDistanceFromCenter = 0.6
	}
	distanceFromStart := max(math.Abs(position.X-startCenter.X), math.Abs(position.Z-startCenter.Z))

	if !atStartBlock && !atJumpBlock && position.Y-float64(start.Y) < 0.094 && distanceFromStart < 0.85 {
		// the jump has to start from the start block
		ctx.LookAt(startCenter)
	} else {
		ctx.LookAt(targetCenter)

		// sneaking keeps the horizontal speed that hitting our head on a
		// block above would reset
		if !ctx.Physics.OnGround && math.Abs(ctx.Physics.Velocity.Y) < 0.25 {
			above := ctx.Position.Up(headClearance)
			blockAbove := ctx.GetBlockState(above.BlockPos())
			blockAheadAbove := ctx.GetBlockState(above.Add(ctx.Physics.Velocity.WithY(0).Mul(5)).BlockPos())
			// overly lenient, but it doesn't matter much
			if !blockAbove.IsCollisionFull() && !blockAheadAbove.IsCollisionEmpty() {
				ctx.Sneak()
			}
		}
	}

	if !atStartBlock && atJumpBlock && distanceFromStart > requiredDistanceFromCenter {
		ctx.Jump()
	}
}

// headClearance is 1.8 + 0.25 added in f64, as Rust does, not exactly.
const headClearance = float64(1.8) + 0.25

func clamp32(v, lo, hi int32) int32 { return max(lo, min(v, hi)) }

func ParkourIsReached(ctx IsReachedCtx) bool {
	pos := PlayerPosToBlockPos(ctx.Position)
	// 0.094 rather than 0 for lily pads
	if pos == ctx.Target && ctx.Position.Y-float64(ctx.Target.Y) < 0.094 {
		return true
	}
	// slabs and the like
	return pos == ctx.Target && ctx.Physics.OnGround
}
