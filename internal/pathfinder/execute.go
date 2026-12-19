package pathfinder

import (
	"math"
	"time"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/physics"
	"azaleajs/internal/registry"
)

// Tick runs azalea's game tick systems in their order: debug particles,
// movement timeout, obstruction check, node reached, executing the move,
// and the two recalculations.
func (p *Pathfinder) Tick(bot Bot) {
	p.mu.Lock()
	defer p.mu.Unlock()

	// the systems that read the world skip a bot that is in none
	inWorld := bot.World() != nil
	if p.debugParticles && inWorld {
		p.debugRenderPathWithParticles(bot)
	}
	if p.executing != nil && inWorld {
		p.timeoutMovement(bot)
	}
	if p.executing != nil && inWorld {
		p.checkForPathObstruction(bot)
	}
	if p.executing != nil && inWorld {
		p.checkNodeReached(bot)
	}
	if p.executing != nil && inWorld {
		if sim, ok := bot.(SimulationBot); ok && p.simulationExecution {
			p.tickExecutePathSimulated(sim)
		} else {
			p.tickExecutePath(bot)
		}
	}
	if p.executing != nil {
		p.recalculateNearEndOfPath(bot)
	}
	if p.executing == nil {
		p.recalculateIfHasGoalButNoPath()
	}
}

func (p *Pathfinder) writeGoto(event gotoEvent) {
	p.inbox.Lock()
	p.pendingGotos = append(p.pendingGotos, event)
	p.inbox.Unlock()
}

func (p *Pathfinder) tickExecutePath(bot Bot) {
	p.executing.TicksSinceLastNodeReached++
	executeNextMove(p.executing, bot)
}

func executeNextMove(e *ExecutingPath, bot Bot) {
	if len(e.Path) == 0 {
		return
	}
	_, mining := bot.Mining()
	ctx := ExecuteCtx{
		Target:            e.Path[0].Target,
		Start:             e.LastReachedNode,
		Position:          bot.Position(),
		Physics:           bot.Physics(),
		IsCurrentlyMining: mining,
		CanMine:           true,
		World:             bot.World(),
		Menu:              bot.Menu(),
		Bot:               bot,
	}
	ctx.OnTickStart()
	e.Path[0].Move.Execute(&ctx)
}

func (p *Pathfinder) checkNodeReached(bot Bot) {
	w := bot.World()
	if w == nil {
		return
	}
	e := p.executing
	position := bot.Position()
	ph := bot.Physics()

skip:
	for {
		n := min(len(e.Path), 60)
		for i := n - 1; i >= 0; i-- {
			edge := e.Path[i]
			reached := IsReachedCtx{Target: edge.Target, Start: e.LastReachedNode, Position: position, Physics: ph}
			extraCheck := true
			if i == len(e.Path)-1 && e.isEmptyQueuedPath() {
				// be strict about velocity and centering on the last node so
				// the bot does not slide off it
				xFromCenter := position.X - (float64(edge.Target.X) + 0.5)
				zFromCenter := position.Z - (float64(edge.Target.Z) + 0.5)
				below, ok := w.GetBlockState(physics.BlockPosBelowThatAffectsMovement(position))
				if !ok {
					below = block.Default(registry.BlockKindAir)
				}
				friction := float64(below.Behavior().Friction)
				scaled := ph.Velocity.Mul(0.4 / (1 - friction))
				xPredicted := math.Abs(xFromCenter + scaled.X)
				zPredicted := math.Abs(zFromCenter + scaled.Z)
				extraCheck = (ph.OnGround || ph.IsInWater()) &&
					PlayerPosToBlockPos(position) == edge.Target &&
					xPredicted < 0.2 && zPredicted < 0.2
			}

			if edge.Move.IsReached(reached) && extraCheck {
				e.Path = e.Path[i+1:]
				e.LastReachedNode = edge.Target
				e.TicksSinceLastNodeReached = 0

				if queued, ok := e.takeQueued(); ok {
					e.Path = queued
					if len(e.Path) == 0 {
						bot.Walk(physics.WalkNone)
						p.executing = nil
						return
					}
					continue skip
				}

				if len(e.Path) == 0 {
					bot.Walk(physics.WalkNone)
					p.executing = nil
					if p.goal != nil && p.goal.goal.Success(edge.Target) {
						p.goal = nil
						p.opts = nil
					}
				}
				return
			}
		}
		return
	}
}

func (p *Pathfinder) timeoutMovement(bot Bot) {
	e := p.executing
	position := bot.Position()
	if len(e.Path) > 0 {
		start := e.LastReachedNode.CenterBottom()
		end := e.Path[0].Target.CenterBottom()
		if s, ok := p.simState.asSimulated(); ok {
			start, end = s.Start.CenterBottom(), s.Target.CenterBottom()
		}
		xzDistance := PointLineDistance3D(position.WithY(0), start.WithY(0), end.WithY(0))
		yDistance := PointLineDistance1D(position.Y, start.Y, end.Y)

		const xzTolerance = 3.0
		// longer moves have more y tolerance, for climbing a hill in one
		yTolerance := float64(start.HorizontalDistanceTo(end)/2) + 1.5

		if xzDistance > xzTolerance || yDistance > yTolerance {
			if p.simState != nil {
				// stop following the simulated run
				p.simState = &simulatingPathState{}
			}
			p.patchPathFromTimeout(bot)
			return
		}
	}

	// mining does not time out while close enough to the block
	if pos, ok := bot.Mining(); ok {
		if pos.DistanceSquaredTo(position.BlockPos()) < 6*6 {
			e.TicksSinceLastNodeReached = 0
			return
		}
	}

	timeout := 2 * 20
	if p.simState != nil {
		// a simulated run skips nodes, so it takes longer to reach one
		timeout = 5 * 20
	}
	if e.TicksSinceLastNodeReached > timeout && !p.isCalculating && len(e.Path) > 0 {
		p.patchPathFromTimeout(bot)
	}
}

func (p *Pathfinder) patchPathFromTimeout(bot Bot) {
	e := p.executing
	e.Queued, e.HasQueued = nil, false
	e.LastReachedNode = PlayerPosToBlockPos(bot.Position())

	if p.opts == nil {
		return
	}
	// fix the path without recalculating all of it; a short result is
	// recalculated near its end anyway
	p.patchPath(bot, 0, min(20, len(e.Path)-1), *p.opts)
	e.TicksSinceLastNodeReached = 0
}

func (p *Pathfinder) recalculateNearEndOfPath(bot Bot) {
	if p.opts == nil {
		return
	}
	e := p.executing
	opts := *p.opts

	// 50 is arbitrary, to recalculate once while nearing the end
	if !((len(e.Path) == 50 || len(e.Path) < 5) && !p.isCalculating && e.IsPathPartial && !e.HasQueued) {
		return
	}
	if p.goal == nil {
		if len(e.Path) == 0 {
			bot.Walk(physics.WalkNone)
		}
		return
	}
	if len(e.Path) == 50 {
		// the end is far off, so a longer search is affordable
		opts.MinTimeout = TimeoutAfter(5 * time.Second)
	} else {
		opts.MinTimeout = TimeoutAfter(time.Second)
	}
	p.writeGoto(gotoEvent{goal: p.goal, opts: opts, recalculation: true})
	p.isCalculating = true

	if len(e.Path) == 0 {
		if queued, ok := e.takeQueued(); ok {
			e.Path = queued
			if len(e.Path) == 0 {
				bot.Walk(physics.WalkNone)
				p.executing = nil
			}
		} else {
			bot.Walk(physics.WalkNone)
			p.executing = nil
		}
	}
}

func (p *Pathfinder) recalculateIfHasGoalButNoPath() {
	if p.retryIn > 0 && p.goal != nil && !p.isCalculating {
		p.retryIn--
		return
	}
	if p.goal != nil && !p.isCalculating && p.opts != nil {
		p.writeGoto(gotoEvent{goal: p.goal, opts: *p.opts, recalculation: true})
		p.isCalculating = true
	}
}

// PointLineDistance3D is the distance from point to the segment from start
// to end.
func PointLineDistance3D(point, start, end core.Vec3) float64 {
	startToEnd := end.Sub(start)
	startToPoint := point.Sub(start)
	if startToPoint.Dot(startToEnd) <= 0 {
		return startToPoint.Length()
	}
	endToPoint := point.Sub(end)
	if endToPoint.Dot(startToEnd) >= 0 {
		return endToPoint.Length()
	}
	return startToEnd.Cross(startToPoint).Length() / startToEnd.Length()
}

// PointLineDistance1D is the distance from point to the range between start
// and end.
func PointLineDistance1D(point, start, end float64) float64 {
	lo, hi := math.Min(start, end), math.Max(start, end)
	switch {
	case point < lo:
		return lo - point
	case point > hi:
		return point - hi
	}
	return 0
}
