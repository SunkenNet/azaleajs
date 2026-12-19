package pathfinder

var MoveDescendForward1 = &Move{Name: "descend_forward_1", Execute: ExecuteDescendMove, IsReached: DescendIsReached}

// UncommonMove is moves that are rarely the cheapest but make execution
// smoother.
func UncommonMove(ctx *MovesCtx, node RelBlockPos) {
	if BaritoneCompat {
		return
	}
	descendForward1Move(ctx, node)
}

// descendForward1Move walks over a one-block gap and drops down past it.
func descendForward1Move(ctx *MovesCtx, pos RelBlockPos) {
	w := ctx.World
	for _, dir := range cardinals {
		delta := RelBlockPos{X: dir.x, Z: dir.z}
		gap := pos.Add(delta)
		horizontal := pos.Add(delta.Mul(2))

		gapFallDistance := w.FallDistance(gap)
		fallDistance := w.FallDistance(horizontal)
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
