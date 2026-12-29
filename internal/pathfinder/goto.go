package pathfinder

import (
	"sync/atomic"
	"time"

	"azaleajs/internal/core"
	"azaleajs/internal/world"
)

// Opts configures how a path is calculated and executed.
type Opts struct {
	SuccessorsFn SuccessorsFn
	AllowMining  bool
	// RetryOnNoPath recalculates when a search found no path at all.
	RetryOnNoPath bool
	// MinTimeout is how long a search runs before it may settle for a
	// partial path, MaxTimeout how long it may run at all.
	MinTimeout, MaxTimeout Timeout
}

// NewOpts is every move, mining allowed, retrying, and a 1 to 5 second
// search.
func NewOpts() Opts {
	return Opts{
		SuccessorsFn:  DefaultMove,
		AllowMining:   true,
		RetryOnNoPath: true,
		MinTimeout:    TimeoutAfter(time.Second),
		MaxTimeout:    TimeoutAfter(5 * time.Second),
	}
}

// goalRef gives a goal an identity, so that a recalculation can tell
// whether the goal it was written for is still the current one.
type goalRef struct{ goal Goal }

type gotoEvent struct {
	goal          *goalRef
	opts          Opts
	recalculation bool
}

// PathEdge is one step of a path: the move to Target and its cost.
type PathEdge struct {
	Target core.BlockPos
	Move   *Move
	Cost   float32
}

// PathFoundEvent is a finished path calculation.
type PathFoundEvent struct {
	Start        core.BlockPos
	Path         []PathEdge
	IsPartial    bool
	SuccessorsFn SuccessorsFn
	AllowMining  bool
	// NumNodes is how many nodes the search expanded.
	NumNodes   int
	SearchTime time.Duration
}

// CalculatePathCtx is everything a path calculation reads.
type CalculatePathCtx struct {
	Start core.BlockPos
	Goal  Goal
	World *world.World
	// GotoID is shared by every calculation of one pathfinder; a calculation
	// that finishes after another started is outdated.
	GotoID *atomic.Uint64
	Mining *MiningCache
	Opts   Opts

	cancelled *atomic.Bool
}

// CalculatePath searches for a path to the goal. It returns nil when another
// calculation started in the meantime.
func CalculatePath(ctx CalculatePathCtx) *PathFoundEvent {
	gotoID := ctx.GotoID.Add(1)

	origin := ctx.Start
	cached := NewCachedWorld(ctx.World, origin)
	defer cached.Release()

	caller := newSuccessorsCaller(cached, ctx.Mining, ctx.Opts.SuccessorsFn)
	goal := ctx.Goal
	var atDeadEnd deadEndCheck
	if d := newDeadEnd(&ctx); d != nil {
		defer d.release()
		atDeadEnd = d.check
	}

	started := time.Now()
	path := aStar(
		OriginRelBlockPos(origin),
		func(n RelBlockPos) float32 { return goal.Heuristic(n.Apply(origin)) },
		caller.call,
		func(n RelBlockPos) bool { return goal.Success(n.Apply(origin)) },
		ctx.Opts.MinTimeout,
		ctx.Opts.MaxTimeout,
		ctx.cancelled,
		atDeadEnd,
	)
	duration := time.Since(started)

	if gotoID != ctx.GotoID.Load() {
		return nil
	}
	if ctx.cancelled != nil && ctx.cancelled.Load() {
		return nil
	}

	mapped := make([]PathEdge, 0, len(path.Movements))
	current := OriginRelBlockPos(origin)
	for _, movement := range path.Movements {
		found := false
		var cost float32
		for _, edge := range caller.call(current) {
			if edge.Target == movement.Target {
				cost = edge.Cost
				found = true
				break
			}
		}
		if !found {
			panic("pathfinder: path should always still be possible because the same world cache is used")
		}
		current = movement.Target
		mapped = append(mapped, PathEdge{Target: movement.Target.Apply(origin), Move: movement.Move, Cost: cost})
	}

	return &PathFoundEvent{
		Start:        ctx.Start,
		Path:         mapped,
		IsPartial:    path.IsPartial,
		SuccessorsFn: ctx.Opts.SuccessorsFn,
		AllowMining:  ctx.Opts.AllowMining,
		NumNodes:     path.NumNodes,
		SearchTime:   duration,
	}
}
