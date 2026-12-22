package pathfinder

import (
	"math"
	"math/bits"

	"azaleajs/internal/core"
	"azaleajs/internal/physics"
)

var MoveParkour = &Move{Name: "parkour", Execute: executeParkourMove, IsReached: ParkourIsReached}

// ParkourMove is jumping over gaps of one to three blocks.
func ParkourMove(ctx *MovesCtx, node RelBlockPos) {
	parkourMove(ctx, node, nil)
}

func parkourMove(ctx *MovesCtx, node RelBlockPos, sides *moveSides) {
	// Only solid blocks allow takeoff. Reuse the floor section
	// forwardMove checked when it covers the starting position.
	if sides != nil && sides.floor != nil {
		if sides.floorAt(sides.center)&classSolid == 0 {
			return
		}
	} else if !ctx.World.IsBlockSolid(node.Down(1)) {
		return
	}
	// Every jump needs two blocks of headroom above the start.
	// Skip all landing checks only when no jump could load another
	// section. At a boundary keep the original order of cache reads.
	if sides != nil && sides.local != nil && node.Y&15 >= 2 && node.fitsSteps(4) {
		x, z := sides.center&15, sides.center>>4&15
		if x >= 4 && x < 12 && z >= 4 && z < 12 && sides.local.cells[sides.center+512]&classPassable == 0 {
			return
		}
	}
	// Check each gap floor once, in the same order as before. Even when
	// a landing fails, a longer jump can still work in that direction.
	dirs := parkourForward1Move(ctx, node, sides)
	if dirs != 0 {
		dirs = parkourGapMove(ctx, node, 2, dirs)
		if dirs != 0 {
			parkourGapMove(ctx, node, 3, dirs)
		}
	}
}

func parkourForward1Move(ctx *MovesCtx, pos RelBlockPos, sides *moveSides) uint8 {
	w := ctx.World
	// Dry forward moves and diagonals have checked the four floors
	// and passages already. A blocked passage can still require a
	// longer jump's landing check, so keep it in dirs.
	known := sides != nil && !sides.inWater
	dirs := uint8(allSides)
	if known {
		dirs &^= sides.floors
	}
	for d, dir := range cardinals {
		if dirs&(1<<d) == 0 {
			continue
		}
		gap := RelBlockPos{X: dir.x, Z: dir.z}
		offset := gap.Mul(2)
		if known {
			if !sides.passable[d] {
				continue
			}
		} else {
			if w.IsBlockStandable(pos.Add(gap).Down(1)) {
				dirs &^= 1 << d
				continue
			}
			if !w.IsPassable(pos.Add(gap)) {
				continue
			}
		}
		ascend, ok := w.parkourLanding(pos.Add(offset), false)
		if !ok {
			continue
		}
		// A level landing proves that the next gap floor is closed,
		// even when the jump itself fails the clearance checks.
		if ascend == 0 {
			dirs &^= 1 << d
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

// Try landings in order, sharing one section read when the entire
// column is inside it. Only two-block gaps allow landing below the start.
func (w *CachedWorld) parkourLanding(pos RelBlockPos, allowDrop bool) (int32, bool) {
	if y := pos.Y & 15; y <= 13 {
		p := pos.Apply(w.origin)
		b := w.section(p)
		i := sectionBlockIndex(p)
		if b.cells[i]&classStandable != 0 && b.bodyFits(i+256) {
			return 1, true
		}
		// Platforms often sit at the bottom of a section. Only read
		// the floor section after the higher landing has failed.
		floor := b
		if y == 0 {
			floor = w.section(p.Down(1))
		}
		j := (i - 256) & (sectionBlocks - 1)
		if floor.cells[j]&classStandable != 0 && b.bodyFits(i) {
			return 0, true
		}
		if allowDrop {
			below := floor
			if y == 1 {
				below = w.section(p.Down(2))
			}
			if below.cells[(j-256)&(sectionBlocks-1)]&classStandable != 0 && floor.cells[j]&b.cells[i]&classPassable != 0 {
				return -1, true
			}
		}
		return 0, false
	}
	if w.IsStandable(pos.Up(1)) {
		return 1, true
	}
	if w.IsStandable(pos) {
		return 0, true
	}
	if allowDrop && w.IsStandable(pos.Down(1)) {
		return -1, true
	}
	return 0, false
}

// parkourGapMove jumps two or three blocks: two walking, landing a block
// up, level or a block down, three sprinting and landing level.
func parkourGapMove(ctx *MovesCtx, pos RelBlockPos, gaps int16, dirs uint8) uint8 {
	w := ctx.World
next:
	for pending := dirs; pending != 0; pending &= pending - 1 {
		d := bits.TrailingZeros8(pending)
		dir := cardinals[d]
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
			var ok bool
			ascend, ok = w.parkourLanding(pos.Add(offset), true)
			if !ok {
				continue
			}
			if ascend == 0 {
				dirs &^= 1 << d
			} else if ascend < 0 {
				cost += float32(FallNBlocksCost[2] / 2)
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
