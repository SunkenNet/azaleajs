package pathfinder

import (
	"math"
	"math/big"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/physics"
)

var (
	MoveForward  = &Move{Name: "forward", Execute: executeForwardMove, IsReached: DefaultIsReached}
	MoveAscend   = &Move{Name: "ascend", Execute: executeAscendMove, IsReached: AscendIsReached}
	MoveDescend  = &Move{Name: "descend", Execute: ExecuteDescendMove, IsReached: DescendIsReached}
	MoveDiagonal = &Move{Name: "diagonal", Execute: executeDiagonalMove, IsReached: DefaultIsReached}
	MoveDownward = &Move{Name: "downward", Execute: executeDownwardMove, IsReached: DefaultIsReached}
)

var inf32 = float32(math.Inf(1))

// BasicMove is walking, ascending, descending, diagonals and digging down.
func BasicMove(ctx *MovesCtx, node RelBlockPos) {
	basicMove(ctx, node, &moveSides{})
}

const allSides = (1 << len(cardinals)) - 1

// Keep the facts already read by forward moves for this expansion only.
// A direction without a checked passage still needs the normal diagonal test.
type moveSides struct {
	local, floor      *sectionClasses
	center            uint32
	inWater, swimOnly bool
	floors            uint8
	checked, passable [4]bool
	falls             [4]uint32 // positive distances already measured for descents
}

// Even within a chunk, adding a step to a relative coordinate can wrap
// around to a different chunk at the signed 16-bit limits.
func (pos RelBlockPos) fitsSteps(n int16) bool {
	return pos.X >= math.MinInt16+n && pos.X <= math.MaxInt16-n &&
		pos.Z >= math.MinInt16+n && pos.Z <= math.MaxInt16-n
}

// The floor is one YZX plane below, wrapping within the floor section.
func (s *moveSides) floorAt(i uint32) uint8 {
	return s.floor.cells[(i-256)&(sectionBlocks-1)]
}

// With four standable floors there are no gaps for a parkour jump.
func basicMove(ctx *MovesCtx, node RelBlockPos, sides *moveSides) {
	p := node.Apply(ctx.World.origin)
	b := ctx.World.section(p)
	i := sectionBlockIndex(p)
	sides.inWater = b.cells[i]&classWater != 0
	// Reuse the center section when it covers all neighbors and jump clearance.
	// At the bottom only the floor is in the section below.
	x, z := p.X&15, p.Z&15
	if (!sides.inWater || p.Y&15 != 0) && x > 0 && x < 15 && z > 0 && z < 15 && p.Y&15 < 14 && node.fitsSteps(1) {
		sides.local, sides.center = b, i
		sides.floor = b
		if p.Y&15 == 0 {
			sides.floor = ctx.World.section(p.Down(1))
		}
	}
	if sides.local != nil && !sides.inWater {
		// Over solid ground without mining we cannot dig down. At
		// y=1 the normal downward check can load another section.
		solidWalk := !ctx.Mining.CanMine() && p.Y&15 != 1 && sides.floor.loaded && sides.floorAt(i)&classSolid != 0
		if solidWalk && sides.openFloor() {
			sides.floors = allSides
			ctx.walkOpenFloor(node)
			return
		}
		localForward(ctx, node, sides)
		// Passable neighbors rule out a step up. Gaps still need descents.
		if solidWalk && sides.passable == [4]bool{true, true, true, true} {
			if sides.floors != allSides {
				descendMove(ctx, node, sides)
			}
			diagonalMove(ctx, node, sides)
			return
		}
	} else {
		forwardMove(ctx, node, sides)
	}
	// In open water with a clear head, every neighboring water cell
	// blocks both a descent through it and an ascent onto it. With
	// water underneath there is no takeoff or fall, either. Stay two
	// steps inside the section so the longer moves load nothing new.
	if sides.inWater && sides.local != nil && !ctx.Mining.CanMine() && b.loaded &&
		x >= 2 && x <= 13 && z >= 2 && z <= 13 && p.Y&15 >= 2 && node.fitsSteps(2) &&
		sides.passable == [4]bool{true, true, true, true} && b.waterBelow(i) {
		diagonalMove(ctx, node, sides)
		sides.swimOnly = true
		return
	}
	ascendMove(ctx, node, sides)
	descendMove(ctx, node, sides)
	// No diagonal can pass between two blocked sides on dry land.
	if sides.local == nil || sides.passable != [4]bool{} {
		diagonalMove(ctx, node, sides)
	}
	downwardMove(ctx, node, sides)
}

// The center is at least one block inside each horizontal boundary.
// Intersect the classifications of the eight surrounding cells in a plane.
func (b *sectionClasses) neighbors(i uint32) uint8 {
	c := b.cells[i-17 : i+18]
	return c[0] & c[1] & c[2] & c[16] & c[18] & c[32] & c[33] & c[34]
}

func (s *moveSides) openFloor() bool {
	i := s.center
	return s.floor.neighbors((i-256)&(sectionBlocks-1))&classStandable != 0 &&
		s.local.neighbors(i)&s.local.neighbors(i+256)&classPassable != 0
}

// Keep forwardMove and diagonalMove order, including ties in A*.
func (ctx *MovesCtx) walkOpenFloor(p RelBlockPos) {
	n, s := p.North(1), p.South(1)
	diag := diagonalBaseCosts[0]
	ctx.Edges = append(ctx.Edges,
		Edge{n, MoveForward, SprintOneBlockCost}, Edge{s, MoveForward, SprintOneBlockCost},
		Edge{p.West(1), MoveForward, SprintOneBlockCost}, Edge{p.East(1), MoveForward, SprintOneBlockCost},
		Edge{n.East(1), MoveDiagonal, diag}, Edge{s.West(1), MoveDiagonal, diag},
		Edge{n.West(1), MoveDiagonal, diag}, Edge{s.East(1), MoveDiagonal, diag})
}

func (b *sectionClasses) waterBelow(i uint32) bool {
	j := i - 256
	return b.cells[j]&b.cells[j-1]&b.cells[j+1]&b.cells[j-16]&b.cells[j+16]&classWater != 0
}

// Cell offsets in the same YZX section, in cardinals order.
var sideOffsets = [4]int32{-16, 16, -1, 1}

func swimForward(ctx *MovesCtx, pos RelBlockPos, sides *moveSides) {
	w := ctx.World
	for d, dir := range cardinals {
		next := pos.Add(RelBlockPos{X: dir.x, Z: dir.z})
		var breakCost float32

		// A diagonal needs both water at the feet and an already
		// passable head, even when mining could clear that block.
		b := sides.local
		i := sides.center + uint32(sideOffsets[d])
		if b == nil {
			p := next.Apply(w.origin)
			b = w.section(p)
			i = sectionBlockIndex(p)
		}
		if b.cells[i]&classWater == 0 {
			continue
		}
		head := next.Up(1)
		if pos.Y&15 == 15 {
			b = w.section(head.Apply(w.origin))
		}
		j := (i + 256) & (sectionBlocks - 1)
		sides.passable[d] = b.cells[j]&classPassable != 0
		if !sides.passable[d] {
			breakCost = w.breakCost(b, j, head, ctx.Mining)
		}

		if breakCost != inf32 {
			ctx.push(next, MoveForward, WalkOneInWaterCost+breakCost)
		}
	}
}

// Forward moves and ascents often revisit a column of the same
// material. Only take the shared price when both cells have already
// been checked for hazards and the section has no price exceptions.
func (b *sectionClasses) sharedPassage(i uint32, mining *MiningCache) (float32, bool) {
	if b.costs != nil || b.cells[i]&b.cells[i+256]&classPriced == 0 || !mining.CanMine() {
		return 0, false
	}
	return b.common + b.common, true
}

// On dry ground all four passages are in one section. Record
// clearance even over gaps, for diagonal and parkour moves.
func localForward(ctx *MovesCtx, pos RelBlockPos, sides *moveSides) {
	b := sides.local
	sides.checked = [4]bool{true, true, true, true}
	for d, dir := range cardinals {
		i := sides.center + uint32(sideOffsets[d])
		sides.passable[d] = b.bodyFits(i)
		if sides.floorAt(i)&classStandable == 0 {
			continue
		}
		sides.floors |= 1 << d
		next := pos.Add(RelBlockPos{X: dir.x, Z: dir.z})
		cost := SprintOneBlockCost
		if !sides.passable[d] {
			breakCost, priced := b.sharedPassage(i, ctx.Mining)
			if !priced {
				breakCost = ctx.World.passage(b, i, next, ctx.Mining)
			}
			if breakCost == inf32 {
				continue
			}
			cost += breakCost
		}
		ctx.push(next, MoveForward, cost)
	}
}

func forwardMove(ctx *MovesCtx, pos RelBlockPos, sides *moveSides) {
	if sides.inWater {
		swimForward(ctx, pos, sides)
		return
	}
	w := ctx.World
	for d, dir := range cardinals {
		next := pos.Add(RelBlockPos{X: dir.x, Z: dir.z})
		var breakCost float32

		p := next.Apply(w.origin)
		floor := p.Down(1)
		b := w.section(floor)
		if b.cells[sectionBlockIndex(floor)]&classStandable == 0 {
			continue
		}
		// The passage is priced below. A dry, non-passable floor
		// also rules out descending in this direction.
		sides.floors |= 1 << d
		if p.Y&15 == 15 {
			breakCost = w.CostForPassing(next, ctx.Mining)
		} else {
			if p.Y&15 == 0 {
				b = w.section(p)
			}
			i := sectionBlockIndex(p)
			sides.checked[d] = true
			sides.passable[d] = b.bodyFits(i)
			if !sides.passable[d] {
				breakCost = w.passage(b, i, next, ctx.Mining)
			}
		}
		if breakCost == inf32 {
			continue
		}
		ctx.push(next, MoveForward, SprintOneBlockCost+breakCost)
	}
}

func executeForwardMove(ctx *ExecuteCtx) {
	center := ctx.Target.Center()
	ctx.JumpIfInWater()
	if ctx.MineWhileAtStart(ctx.Target.Up(1)) {
		return
	}
	if ctx.MineWhileAtStart(ctx.Target) {
		return
	}
	ctx.LookAt(center)
	ctx.Sprint(physics.SprintForward)
}

func ascendMove(ctx *MovesCtx, pos RelBlockPos, sides *moveSides) {
	w := ctx.World
	// ascending from a bottom slab onto a full block is not possible
	var unusualShape bool
	if sides.floor != nil {
		unusualShape = sides.floorAt(sides.center)&classSolid == 0
	} else {
		unusualShape = !w.IsBlockSolid(pos.Down(1))
	}
	stairFacing := ""
	if unusualShape && !sides.inWater {
		facing, ok := validateStairAndGetFacing(w.GetBlockState(pos.Down(1)))
		if !ok {
			return
		}
		stairFacing = facing
	}

	var breakCost1 float32
	if sides.local != nil {
		breakCost1 = w.breakCost(sides.local, sides.center+512, pos.Up(2), ctx.Mining)
	} else {
		breakCost1 = w.CostForBreakingBlock(pos.Up(2), ctx.Mining)
	}
	if breakCost1 == inf32 {
		return
	}
	baseCost := max(WalkOneBlockCost, JumpOneBlockCost) + JumpPenalty + breakCost1

	for i, dir := range cardinals {
		if stairFacing != "" && stairFacing != cardinalFacingNames[i] {
			continue
		}
		target := pos.Add(RelBlockPos{X: dir.x, Y: 1, Z: dir.z})
		var breakCost2 float32
		if b := sides.local; b != nil {
			j := sides.center + uint32(sideOffsets[i])
			if b.cells[j]&classStandable == 0 {
				continue
			}
			var priced bool
			breakCost2, priced = b.sharedPassage(j+256, ctx.Mining)
			if !priced {
				breakCost2 = w.passage(b, j+256, target, ctx.Mining)
			}
		} else {
			breakCost2 = w.CostForStanding(target, ctx.Mining)
		}
		if breakCost2 == inf32 {
			continue
		}
		ctx.push(target, MoveAscend, baseCost+breakCost2)
	}
}

var cardinalFacingNames = [4]string{"north", "south", "west", "east"}

// validateStairAndGetFacing is the facing of a bottom-half block with a
// cardinal facing, such as a stair.
func validateStairAndGetFacing(state block.State) (string, bool) {
	if half, ok := state.ValueName(block.PropTopBottom); !ok || half != "bottom" {
		return "", false
	}
	return state.ValueName(block.PropFacingCardinal)
}

func executeAscendMove(ctx *ExecuteCtx) {
	target, start, position, p := ctx.Target, ctx.Start, ctx.Position, ctx.Physics

	ctx.JumpIfInWater()
	if ctx.MineWhileAtStart(start.Up(2)) {
		return
	}
	if ctx.MineWhileAtStart(target) {
		return
	}
	if ctx.MineWhileAtStart(target.Up(1)) {
		return
	}

	targetCenter := target.Center()
	ctx.LookAt(targetCenter)
	ctx.Walk(physics.WalkForward)

	// don't fall when moving too fast in the wrong direction
	xAxis := target.X - start.X
	zAxis := target.Z - start.Z
	xAbs := float64(abs32(xAxis))
	zAbs := float64(abs32(zAxis))

	flatDistanceToNext := float64(xAbs*(targetCenter.X-position.X)) + float64(zAbs*(targetCenter.Z-position.Z))
	sideDistance := float64(zAbs*math.Abs(targetCenter.X-position.X)) + float64(xAbs*math.Abs(targetCenter.Z-position.Z))
	lateralMotion := float64(xAbs*p.Velocity.Z) + float64(zAbs*p.Velocity.X)
	if math.Abs(lateralMotion) > 0.1 {
		return
	}
	if flatDistanceToNext > 1.2 || sideDistance > 0.2 {
		return
	}

	// a stair facing the way we go is walked up, not jumped
	if facing, ok := validateStairAndGetFacing(ctx.GetBlockState(target.Down(1))); ok {
		expected := ""
		switch {
		case xAxis == 0 && zAxis == 1:
			expected = "north"
		case xAxis == 1 && zAxis == 0:
			expected = "east"
		case xAxis == 0 && zAxis == -1:
			expected = "south"
		case xAxis == -1 && zAxis == 0:
			expected = "west"
		}
		if expected != "" && facing == expected {
			return
		}
	}

	if PlayerPosToBlockPos(position) == start && float64(target.Y)-position.Y > 0.5 {
		ctx.Jump()
	}
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func AscendIsReached(ctx IsReachedCtx) bool {
	pos := ctx.Position.BlockPos()
	return pos == ctx.Target || pos == ctx.Target.Down(1)
}

// A solid, dry floor immediately below the passage gives a zero-length
// fall. Check it in the section already used for the two break costs.
// Keep pricing first, including falling blocks and liquid checks.
func (w *CachedWorld) descentPassage(pos RelBlockPos, mining *MiningCache) float32 {
	if y := pos.Y & 15; y == 0 || y == 15 {
		return w.CostForPassing(pos, mining)
	}
	p := pos.Apply(w.origin)
	b := w.section(p)
	i := sectionBlockIndex(p)
	cost := w.passage(b, i, pos, mining)
	if b.cells[i-256]&(classPassable|classWater) == 0 {
		return inf32
	}
	return cost
}

func descendMove(ctx *MovesCtx, pos RelBlockPos, sides *moveSides) {
	floors := sides.floors
	if floors == allSides {
		return
	}
	w := ctx.World
	for d, dir := range cardinals {
		if floors&(1<<d) != 0 {
			continue
		}
		horizontal := pos.Add(RelBlockPos{X: dir.x, Z: dir.z})

		var breakCost1 float32
		var fallDistance uint32
		if b := sides.local; b != nil && (pos.Y&15 >= 4 || pos.Y&15 == 0) && int64(pos.Y)-4 >= int64(w.minY) {
			// The four possible landing cells share the floor section,
			// including when the passage is at the bottom of its section.
			i := sides.center + uint32(sideOffsets[d])
			breakCost1 = w.passage(b, i, horizontal, ctx.Mining)
			if breakCost1 == inf32 {
				continue
			}
			fallDistance = sides.floor.shortFall((i - 256) & (sectionBlocks - 1))
		} else {
			breakCost1 = w.descentPassage(horizontal, ctx.Mining)
			if breakCost1 == inf32 {
				continue
			}
			fallDistance = w.fallDistance(horizontal, 4)
		}
		sides.falls[d] = fallDistance
		if fallDistance > 3 {
			continue
		}
		intoWater := false
		if fallDistance == 0 {
			if !w.IsBlockWater(horizontal.Down(1)) {
				continue
			}
			fallDistance = 1
			intoWater = true
		}
		target := horizontal.Down(int32(fallDistance))

		var breakCost2 float32
		switch {
		case intoWater:
			breakCost2 = w.CostForBreakingBlock(target.Up(1), ctx.Mining)
			if breakCost2 == inf32 {
				continue
			}
			breakCost2 += EnterWaterPenalty
		case fallDistance == 1:
			// only mine when descending one block
			breakCost2 = w.CostForStanding(target, ctx.Mining)
			if breakCost2 == inf32 {
				continue
			}
		default:
			if !w.IsStandable(target) {
				continue
			}
		}

		cost := WalkOffBlockCost + max(FallNBlocksCost[fallDistance], CenterAfterFallCost) + breakCost1 + breakCost2
		ctx.push(target, MoveDescend, cost)
	}
}

// ExecuteDescendMove walks off the edge towards the target, looking past it
// so as not to spin while falling.
func ExecuteDescendMove(ctx *ExecuteCtx) {
	target, start, position := ctx.Target, ctx.Start, ctx.Position

	for i := start.Y - target.Y + 1; i >= 0; i-- {
		if ctx.MineWhileAtStart(target.Up(i)) {
			return
		}
	}

	startCenter := start.Center()
	center := target.Center()

	fromTarget := center.Sub(position).HorizontalDistance()
	fromStart := start.Center().Sub(position).HorizontalDistance()

	destAhead := core.Vec3{
		X: startCenter.X + float64((center.X-startCenter.X)*1.5),
		Y: center.Y,
		Z: startCenter.Z + float64((center.Z-startCenter.Z)*1.5),
	}

	if position.BlockPos().HorizontalDistanceSquaredTo(target) > 0 || fromTarget > 0.25 {
		if fromStart < 1.25 {
			ctx.LookAt(destAhead)
		} else {
			ctx.LookAt(center)
		}
		ctx.Walk(physics.WalkForward)
	} else {
		ctx.Walk(physics.WalkNone)
	}
}

func DescendIsReached(ctx IsReachedCtx) bool {
	target, start := ctx.Target, ctx.Start
	destAhead := core.BlockPos{X: start.X + (target.X-start.X)*2, Y: target.Y, Z: start.Z + (target.Z-start.Z)*2}
	pos := PlayerPosToBlockPos(ctx.Position)
	if pos == target || pos == destAhead {
		return ctx.Position.Y-float64(target.Y) < 0.5
	}
	return pos.Up(1) == target && ctx.Physics.OnGround
}

// mulAdd32 is f32::mul_add: a*b+c rounded once.
func mulAdd32(a, b, c float32) float32 {
	product := new(big.Float).SetPrec(256).Mul(big.NewFloat(float64(a)), big.NewFloat(float64(b)))
	sum := new(big.Float).SetPrec(256).Add(product, big.NewFloat(float64(c)))
	f, _ := sum.Float32()
	return f
}

// diagonalBaseCosts are the sprint and swim costs times √2, plus a little
// so that straight moves win ties.
var diagonalBaseCosts = [2]float32{
	mulAdd32(SprintOneBlockCost, float32(math.Sqrt2), 0.001),
	mulAdd32(WalkOneInWaterCost, float32(math.Sqrt2), 0.001),
}

func swimDiagonal(ctx *MovesCtx, pos RelBlockPos, sides *moveSides) {
	w := ctx.World
	for i, dir := range cardinals {
		// Swimming requires both passages to be clear, even with mining.
		if !sides.passable[i] || !sides.passable[cardinalRight[i]] {
			continue
		}
		right := cardinals[cardinalRight[i]]
		target := pos.Add(RelBlockPos{X: dir.x + right.x, Z: dir.z + right.z})
		if b := sides.local; b != nil {
			j := sides.center + uint32(sideOffsets[i]+sideOffsets[cardinalRight[i]])
			if b.cells[j]&classWater == 0 || b.cells[j+256]&classPassable == 0 {
				continue
			}
		} else if !w.IsBlockWater(target) || !w.IsBlockPassable(target.Up(1)) {
			continue
		}

		ctx.push(target, MoveDiagonal, diagonalBaseCosts[1])
	}
}

func diagonalMove(ctx *MovesCtx, pos RelBlockPos, sides *moveSides) {
	if sides.inWater {
		swimDiagonal(ctx, pos, sides)
		return
	}
	w := ctx.World
	baseCost := diagonalBaseCosts[0]
	// Each side borders two diagonals. Read it only at its first use
	// to preserve the order in which sections enter the cache.
	checked, passable := &sides.checked, &sides.passable
	for i, dir := range cardinals {
		right := cardinals[cardinalRight[i]]
		offset := RelBlockPos{X: dir.x + right.x, Z: dir.z + right.z}
		leftPos := RelBlockPos{X: pos.X + dir.x, Y: pos.Y, Z: pos.Z + dir.z}
		rightPos := RelBlockPos{X: pos.X + right.x, Y: pos.Y, Z: pos.Z + right.z}

		cost := baseCost
		j := cardinalRight[i]
		if !checked[i] {
			passable[i] = w.IsPassable(leftPos)
			checked[i] = true
		}
		if !checked[j] {
			passable[j] = w.IsPassable(rightPos)
			checked[j] = true
		}
		leftPassable, rightPassable := passable[i], passable[j]
		if !leftPassable && !rightPassable {
			continue
		}

		target := pos.Add(offset)
		if b := sides.local; b != nil {
			j := sides.center + uint32(sideOffsets[i]+sideOffsets[cardinalRight[i]])
			if sides.floorAt(j)&classStandable == 0 || !b.bodyFits(j) {
				continue
			}
		} else if !w.IsStandable(target) {
			continue
		}

		if !leftPassable || !rightPassable {
			// probably hugging a wall
			cost += float32(WalkOneBlockCost / 2)
		}
		ctx.push(target, MoveDiagonal, cost)
	}
}

func executeDiagonalMove(ctx *ExecuteCtx) {
	targetCenter := ctx.Target.Center()
	ctx.JumpIfInWater()
	ctx.LookAt(targetCenter)
	ctx.Sprint(physics.SprintForward)
}

// downwardMove digs straight down onto a solid block.
func downwardMove(ctx *MovesCtx, pos RelBlockPos, sides *moveSides) {
	w := ctx.World
	var breakCost float32
	if sides.floor != nil && pos.Y&15 != 1 {
		if sides.floor.cells[(sides.center-512)&(sectionBlocks-1)]&classSolid == 0 {
			return
		}
		breakCost = w.breakCost(sides.floor, (sides.center-256)&(sectionBlocks-1), pos.Down(1), ctx.Mining)
	} else {
		if !w.IsBlockSolid(pos.Down(2)) {
			return
		}
		breakCost = w.CostForBreakingBlock(pos.Down(1), ctx.Mining)
	}
	if breakCost == inf32 {
		return
	}
	ctx.push(pos.Down(1), MoveDownward, FallNBlocksCost[1]+breakCost)
}

func executeDownwardMove(ctx *ExecuteCtx) {
	target, position := ctx.Target, ctx.Position
	targetCenter := target.Center()
	fromTarget := targetCenter.Sub(position).HorizontalDistance()

	switch {
	case fromTarget > 0.25:
		ctx.LookAt(targetCenter)
		ctx.Walk(physics.WalkForward)
	case ctx.MineWhileAtStart(target):
		ctx.Walk(physics.WalkNone)
	case position.BlockPos() != target:
		ctx.LookAt(targetCenter)
		ctx.Walk(physics.WalkForward)
	default:
		ctx.Walk(physics.WalkNone)
	}
}
