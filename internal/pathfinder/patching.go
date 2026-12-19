package pathfinder

import (
	"time"

	"azaleajs/internal/core"
)

// obstructionCheckBudget bounds the time spent per tick checking the path.
const obstructionCheckBudget = 10 * time.Millisecond

// obstructionCheckTicks: the check walks every edge through every move type
// on a fresh cached world, so a walking bot checks on reaching a node and
// every 5 ticks between nodes rather than every tick.
const obstructionCheckTicks = 5

func (p *Pathfinder) checkForPathObstruction(bot Bot) {
	if p.opts == nil || p.executing.TicksSinceLastNodeReached%obstructionCheckTicks != 0 {
		return
	}
	opts := *p.opts
	e := p.executing
	w := bot.World()

	origin := e.LastReachedNode
	cached := newCachedWorld(w, origin, true)
	caller := newSuccessorsCaller(cached, NewMiningCache(miningMenu(bot, opts.AllowMining)), opts.SuccessorsFn)
	obstructed, ok := CheckPathObstructed(origin, RelBlockPosFromOrigin(origin, e.LastReachedNode), e.Path, caller.call, obstructionCheckBudget)
	cached.Release()
	if !ok {
		return
	}

	// near the end a patch is not worth it: cut the path and let it be
	// recalculated as partial
	if obstructed+5 > len(e.Path) {
		e.Path = e.Path[:obstructed]
		e.IsPathPartial = true
		return
	}

	// patch up to 20 nodes
	end := min(obstructed+20, len(e.Path)-1)
	p.patchPath(bot, obstructed, end, opts)
}

// patchPath recalculates the nodes from first to last of the executing
// path. The search is short, so the range should be about 20 nodes.
func (p *Pathfinder) patchPath(bot Bot, first, last int, opts Opts) {
	e := p.executing
	patchStart := e.LastReachedNode
	if first > 0 {
		patchStart = e.Path[first-1].Target
	}
	patchEnd := e.Path[last].Target

	patchOpts := opts
	patchOpts.MinTimeout = TimeoutNodes(10_000)
	patchOpts.MaxTimeout = TimeoutNodes(10_000)
	// the search is short enough to run on the tick
	event := CalculatePath(CalculatePathCtx{
		Start:  patchStart,
		Goal:   BlockPosGoal{patchEnd},
		World:  bot.World(),
		GotoID: &p.gotoID,
		Mining: NewMiningCache(miningMenu(bot, opts.AllowMining)),
		Opts:   patchOpts,
	})

	// a calculation that was running is outdated now
	p.isCalculating = false

	var newPath []PathEdge
	newPath = append(newPath, e.Path[:first]...)
	complete := false
	if event != nil && len(event.Path) > 0 {
		newPath = append(newPath, event.Path...)
		if !event.IsPartial {
			// azalea keeps the patch's end node twice, as its last edge and
			// the old path's
			newPath = append(newPath, e.Path[last:]...)
			complete = true
		}
	}
	e.Path = newPath
	if !complete {
		e.IsPathPartial = true
	}
}

// CheckPathObstructed is the index of the first edge of path that can no
// longer be taken, or costs more than it did. The edge being executed is
// never reported. It gives up without a result after timeout.
func CheckPathObstructed(origin core.BlockPos, current RelBlockPos, path []PathEdge, successors func(RelBlockPos) []Edge, timeout time.Duration) (int, bool) {
	started := time.Now()
	for i, edge := range path {
		if time.Since(started) > timeout {
			break
		}
		target := RelBlockPosFromOrigin(origin, edge.Target)
		obstructed := true
		for _, candidate := range successors(current) {
			if candidate.Target == target {
				obstructed = candidate.Cost > edge.Cost
				break
			}
		}
		current = target
		if obstructed {
			// the edge being executed is usually too late to change
			if i == 0 {
				continue
			}
			return i, true
		}
	}
	return 0, false
}
