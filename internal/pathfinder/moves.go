package pathfinder

import (
	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/inventory"
	"azaleajs/internal/physics"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// BaritoneCompat re-implements Baritone's quirks and drops the moves it
// lacks, for comparing paths with Baritone's.
const BaritoneCompat = false

// Move is a kind of movement: how to execute it and when it is done.
type Move struct {
	Name      string
	Execute   func(*ExecuteCtx)
	IsReached func(IsReachedCtx) bool
}

// MovesCtx is what a successors function reads and appends edges to.
type MovesCtx struct {
	Edges  []Edge
	World  *CachedWorld
	Mining *MiningCache
}

func (c *MovesCtx) push(target RelBlockPos, move *Move, cost float32) {
	c.Edges = append(c.Edges, Edge{Target: target, Move: move, Cost: cost})
}

// SuccessorsFn appends the edges out of a node.
type SuccessorsFn func(ctx *MovesCtx, node RelBlockPos)

// DefaultMove is every move.
func DefaultMove(ctx *MovesCtx, node RelBlockPos) {
	var sides moveSides
	basicMove(ctx, node, &sides)
	if sides.swimOnly {
		return
	}
	if sides.floors != allSides {
		parkourMove(ctx, node, &sides)
	}
	if !BaritoneCompat {
		descendForward1Move(ctx, node, &sides)
	}
}

// successorsCaller reuses one edge buffer for every call.
type successorsCaller struct {
	ctx MovesCtx
	fn  SuccessorsFn
}

func newSuccessorsCaller(w *CachedWorld, mining *MiningCache, fn SuccessorsFn) *successorsCaller {
	// Borrow scratch space until the world is released. A second
	// caller on the same view must still get a separate edge buffer.
	if w.caller.fn != nil {
		return standaloneCaller(w, mining, fn)
	}
	w.caller = successorsCaller{ctx: MovesCtx{Edges: w.edges[:0], World: w, Mining: mining}, fn: fn}
	return &w.caller
}

func standaloneCaller(w *CachedWorld, mining *MiningCache, fn SuccessorsFn) *successorsCaller {
	return &successorsCaller{ctx: MovesCtx{Edges: make([]Edge, 0, len(w.edges)), World: w, Mining: mining}, fn: fn}
}

func (s *successorsCaller) call(pos RelBlockPos) []Edge {
	s.ctx.Edges = s.ctx.Edges[:0]
	s.fn(&s.ctx, pos)
	return s.ctx.Edges
}

// CallSuccessorsFn is the edges out of pos, in a new slice.
func CallSuccessorsFn(w *CachedWorld, mining *MiningCache, fn SuccessorsFn, pos RelBlockPos) []Edge {
	// This slice can outlive the search, so it cannot use w.edges.
	return standaloneCaller(w, mining, fn).call(pos)
}

// ExecuteCtx is what a move reads and does on one tick of following a path.
type ExecuteCtx struct {
	// Target is the node being walked to, Start the last one reached.
	Target, Start     core.BlockPos
	Position          core.Vec3
	Physics           *physics.Physics
	IsCurrentlyMining bool
	CanMine           bool
	World             *world.World
	Menu              *inventory.Menu
	Bot               Bot
}

func (c *ExecuteCtx) OnTickStart() { c.Bot.SetCrouching(false) }

// LookAt looks towards position, level with the eyes.
func (c *ExecuteCtx) LookAt(position core.Vec3) {
	c.Bot.LookAt(core.Vec3{X: position.X, Y: c.Position.Up(1.53).Y, Z: position.Z})
}

func (c *ExecuteCtx) LookAtExact(position core.Vec3) { c.Bot.LookAt(position) }

func (c *ExecuteCtx) Sprint(d physics.SprintDirection) { c.Bot.Sprint(d) }

func (c *ExecuteCtx) Walk(d physics.WalkDirection) { c.Bot.Walk(d) }

func (c *ExecuteCtx) Jump() { c.Bot.Jump() }

func (c *ExecuteCtx) Sneak() { c.Bot.SetCrouching(true) }

func (c *ExecuteCtx) JumpIfInWater() {
	if c.Physics.IsInWater() {
		c.Jump()
	}
}

// GetBlockState is the block at pos, air where nothing is loaded.
func (c *ExecuteCtx) GetBlockState(pos core.BlockPos) block.State {
	state, _ := c.World.GetBlockState(pos)
	return state
}

// ShouldMine reports whether the block could be mined.
func (c *ExecuteCtx) ShouldMine(pos core.BlockPos) bool {
	return ShouldMineBlockState(c.GetBlockState(pos))
}

// Mine starts mining the block with the best tool, and reports whether it
// is being mined.
func (c *ExecuteCtx) Mine(pos core.BlockPos) bool {
	if !c.CanMine {
		return false
	}
	state := c.GetBlockState(pos)
	if IsBlockStatePassable(state) {
		return false
	}
	best := BestToolInHotbarForBlock(state, c.Menu)
	c.Bot.SetSelectedHotbarSlot(uint8(best.Index))
	c.IsCurrentlyMining = true
	c.Walk(physics.WalkNone)
	c.LookAtExact(pos.Center())
	c.Bot.StartMining(pos)
	return true
}

// MineWhileAtStart mines the block once standing at the start node, and
// walks back to it first otherwise. It reports whether the block needs
// mining.
func (c *ExecuteCtx) MineWhileAtStart(pos core.BlockPos) bool {
	fromStart := c.Start.Center().Sub(c.Position).HorizontalDistance()
	atStart := PlayerPosToBlockPos(c.Position) == c.Start && fromStart < 0.25
	if !c.ShouldMine(pos) {
		return false
	}
	if atStart {
		c.LookAt(pos.Center())
		c.Mine(pos)
	} else {
		c.LookAt(c.Start.Center())
		c.Walk(physics.WalkForward)
	}
	return true
}

// ShouldMineBlockState reports whether a block is in the way: not passable
// and not water.
func ShouldMineBlockState(state block.State) bool {
	return !IsBlockStatePassable(state) && state.Block() != registry.BlockKindWater
}

// IsReachedCtx is what a move's IsReached reads.
type IsReachedCtx struct {
	Target, Start core.BlockPos
	Position      core.Vec3
	Physics       *physics.Physics
}

// DefaultIsReached reports being in the target block, or just above it
// while swimming.
func DefaultIsReached(ctx IsReachedCtx) bool {
	pos := PlayerPosToBlockPos(ctx.Position)
	if pos == ctx.Target {
		return true
	}
	return ctx.Physics.IsInWater() && pos.Down(1) == ctx.Target
}

// PlayerPosToBlockPos is the block a player at position stands in, counting
// non-full blocks such as farmland as the block above.
func PlayerPosToBlockPos(position core.Vec3) core.BlockPos { return position.Up(0.5).BlockPos() }
