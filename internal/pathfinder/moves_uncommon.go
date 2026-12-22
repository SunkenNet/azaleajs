package pathfinder

var MoveDescendForward1 = &Move{Name: "descend_forward_1", Execute: ExecuteDescendMove, IsReached: DescendIsReached}

// UncommonMove is moves that are rarely the cheapest but make execution
// smoother.
func UncommonMove(ctx *MovesCtx, node RelBlockPos) {
	if BaritoneCompat {
		return
	}
	descendForward1Move(ctx, node, 0)
}

// descendForward1Move walks over a one-block gap and drops down past it.
func descendForward1Move(ctx *MovesCtx, pos RelBlockPos, floors uint8) {
	w := ctx.World
	for d, dir := range cardinals {
		delta := RelBlockPos{X: dir.x, Z: dir.z}
		gap := pos.Add(delta)
		horizontal := pos.Add(delta.Mul(2))

		var gapFallDistance uint32
		if floors&(1<<d) == 0 {
			gapFallDistance = w.fallDistance(gap, 4)
		}
		if gapFallDistance == 0 {
			// The landing cannot be below a closed gap. Still visit a
			// new chunk in the original order for bounded-cache collisions.
			if gap.Apply(w.origin).ChunkPos() != horizontal.Apply(w.origin).ChunkPos() {
				w.fallDistance(horizontal, 4)
			}
			continue
		}
		fallDistance := w.fallDistance(horizontal, 4)
		if fallDistance == 0 || fallDistance > 3 || gapFallDistance < fallDistance {
			continue
		}
		target := horizontal.Down(int32(fallDistance))

		if !w.IsPassable(horizontal) {
			continue
		}
		if !w.IsPassable(gap) {
			continue
		}
		if !w.IsStandable(target) {
			continue
		}

		cost := WalkOffBlockCost + WalkOneBlockCost + max(fallCost(fallDistance), CenterAfterFallCost)
		ctx.push(target, MoveDescendForward1, cost)
	}
}
