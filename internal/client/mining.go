package client

import (
	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/item"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

// checkIsInteractionRestricted is azalea's check_is_interaction_restricted.
func (c *Client) checkIsInteractionRestricted(pos core.BlockPos) bool {
	switch c.gameMode {
	case core.Adventure:
		if c.heldItem().IsEmpty() {
			return true
		}
		if _, ok := c.holder.Shared.GetBlockState(pos); !ok {
			return true
		}
		return false
	case core.Spectator:
		return true
	}
	return false
}

func (c *Client) isSameMiningTarget(target core.BlockPos) bool {
	j := c.joined
	return j.minePos != nil && *j.minePos == target && c.heldItem().Equal(j.mineItem)
}

// mineProgress is azalea's get_mine_progress with the client's own state.
func (c *Client) mineProgress(state block.State, held item.ItemStack) float32 {
	var attrs entity.Attributes
	var effects entity.ActiveEffects
	c.selfView(func(e *entity.Entity) {
		attrs = e.Attributes.Clone()
		effects = e.Effects
	})
	return entity.Miner{
		Held:        held,
		Attributes:  &attrs,
		Effects:     effects,
		FluidOnEyes: c.fluidOnEyes,
		OnGround:    c.body.Physics.OnGround,
	}.MineProgress(state)
}

func (c *Client) swingArm() { c.sendGame(&game.ServerboundPunch{}) }

func (c *Client) handleAutoMine() {
	if !c.leftClickMine {
		return
	}
	looked := c.lookingAt()
	if looked == nil {
		return
	}
	hit, ok := looked.BlockHit()
	if ok && (c.mining == nil || !c.isSameMiningTarget(hit.BlockPos)) {
		c.msgs.startMining = append(c.msgs.startMining, startMiningRequest{pos: hit.BlockPos, force: true})
	} else if c.mining != nil && looked.Miss() {
		c.msgs.stopMining++
	}
}

// handleStartMiningBlockEvent queues mining a block; without force the
// client must be looking at it.
func (c *Client) handleStartMiningBlockEvent(e startMiningRequest) {
	looked := c.lookingAt()
	if looked == nil {
		return
	}
	hit, looking := looked.BlockHit()
	looking = looking && hit.BlockPos == e.pos
	if e.force {
		dir := core.Down
		if looking {
			dir = hit.Direction
		} else {
			c.log.Debug("start mining a block not looked at; picking an arbitrary direction", "pos", e.pos)
		}
		c.miningQueued = &miningQueued{pos: e.pos, dir: dir, force: true}
		return
	}
	if !looking {
		c.log.Warn("start mining with force=false but not looking at the block", "pos", e.pos)
		return
	}
	c.miningQueued = &miningQueued{pos: e.pos, dir: hit.Direction}
}

func (c *Client) handleStopMiningBlockEvent() {
	j := c.joined
	if j == nil || j.minePos == nil {
		return
	}
	c.sendGame(&game.ServerboundPlayerAction{Action: game.PlayerActionKindAbortDestroyBlock, Pos: *j.minePos, Direction: core.Down})
	c.mining = nil
	j.mineProgress = 0
}

func (c *Client) updateMiningComponent() {
	if c.mining == nil {
		return
	}
	looked := c.lookingAt()
	if looked == nil {
		return
	}
	if hit, ok := looked.BlockHit(); ok {
		if c.mining.Force && hit.BlockPos != c.mining.Pos {
			return
		}
		c.mining.Pos = hit.BlockPos
		c.mining.Dir = hit.Direction
		return
	}
	if c.mining.Force {
		return
	}
	c.mining = nil
}

func (c *Client) handleMiningQueued() {
	q := c.miningQueued
	if q == nil {
		return
	}
	c.miningQueued = nil
	j := c.joined
	if c.checkIsInteractionRestricted(q.pos) {
		return
	}
	if c.mining != nil && q.force {
		c.mining.Force = true
	}
	if c.gameMode == core.Creative {
		seq := j.prediction.StartPredicting()
		c.sendGame(&game.ServerboundPlayerAction{Action: game.PlayerActionKindStartDestroyBlock, Pos: q.pos, Direction: q.dir, Seq: seq})
		c.finishMiningBlock(q.pos)
		j.mineDelay = 5
		c.swingArm()
		return
	}
	if c.mining != nil && c.isSameMiningTarget(q.pos) {
		return
	}
	var abort *game.ServerboundPlayerAction
	if c.mining != nil && j.minePos != nil {
		abort = &game.ServerboundPlayerAction{Action: game.PlayerActionKindAbortDestroyBlock, Pos: *j.minePos, Direction: q.dir}
	}
	state, _ := c.holder.Shared.GetBlockState(q.pos)
	solid := !physics.OutlineShape(state, q.pos).IsEmpty()
	held := c.heldItem()
	instant := solid && c.mineProgress(state, held) >= 1
	if !instant {
		c.mining = &Mining{Pos: q.pos, Dir: q.dir, Force: q.force}
		pos := q.pos
		j.minePos = &pos
		j.mineItem = held
		j.mineProgress = 0
		j.mineTicks = 0
	}
	seq := j.prediction.StartPredicting()
	if abort != nil {
		c.sendGame(abort)
	}
	if instant {
		c.finishMiningBlock(q.pos)
	}
	c.sendGame(&game.ServerboundPlayerAction{Action: game.PlayerActionKindStartDestroyBlock, Pos: q.pos, Direction: q.dir, Seq: seq})
	c.swingArm()
}

func (c *Client) decrementMineDelay() {
	if c.joined.mineDelay > 0 {
		c.joined.mineDelay--
	}
}

func (c *Client) continueMiningBlock() {
	m := c.mining
	if m == nil {
		return
	}
	j := c.joined
	if c.gameMode == core.Creative {
		j.mineDelay = 5
		seq := j.prediction.StartPredicting()
		c.sendGame(&game.ServerboundPlayerAction{Action: game.PlayerActionKindStartDestroyBlock, Pos: m.Pos, Direction: m.Dir, Seq: seq})
		c.finishMiningBlock(m.Pos)
		c.swingArm()
		return
	}
	if !m.Force && !c.isSameMiningTarget(m.Pos) {
		c.miningQueued = &miningQueued{pos: m.Pos, dir: m.Dir}
		return
	}
	state, _ := c.holder.Shared.GetBlockState(m.Pos)
	if state.IsAir() {
		c.mining = nil
		return
	}
	j.mineProgress += c.mineProgress(state, j.mineItem)
	j.mineTicks++
	if j.mineProgress >= 1 {
		c.mining = nil
		c.miningQueued = nil
		seq := j.prediction.StartPredicting()
		c.finishMiningBlock(m.Pos)
		c.sendGame(&game.ServerboundPlayerAction{Action: game.PlayerActionKindStopDestroyBlock, Pos: m.Pos, Direction: m.Dir, Seq: seq})
		j.mineProgress = 0
		j.mineTicks = 0
		j.mineDelay = 5
	}
	c.swingArm()
}

// finishMiningBlock is handle_finish_mining_block_observer: the block
// becomes its fluid, remembering the server's state until it acknowledges.
func (c *Client) finishMiningBlock(pos core.BlockPos) {
	j := c.joined
	if c.checkIsInteractionRestricted(pos) {
		return
	}
	if c.gameMode == core.Creative {
		held := c.heldItem().Kind
		if held == registry.ItemKindTrident || held == registry.ItemKindDebugStick || isSword(held) {
			return
		}
	}
	w := c.holder.Shared
	state, ok := w.GetBlockState(pos)
	if !ok {
		return
	}
	kind := state.Block()
	if !(j.abilities.InstantBreak && j.permissionLevel >= 2) && (kind == registry.BlockKindCommandBlock || kind == registry.BlockKindStructureBlock) {
		return
	}
	if state.IsAir() {
		return
	}
	// What is looked at is as of the last update, when this block was there.
	c.lookingAt()
	old, _ := w.SetBlockState(pos, blockStateForFluid(physics.FluidOf(state)))
	j.prediction.retainKnownServerState(pos, old, c.body.Position)
}

// blockStateForFluid is azalea's From<FluidState> for BlockState, which
// gives a fluid's amount as the block's level.
func blockStateForFluid(f physics.FluidState) block.State {
	var kind registry.BlockKind
	switch f.Kind {
	case physics.FluidWater:
		kind = registry.BlockKindWater
	case physics.FluidLava:
		kind = registry.BlockKindLava
	default:
		return block.Default(registry.BlockKindAir)
	}
	s := block.Default(kind)
	if p, ok := block.PropertyOf(kind, "level"); ok {
		if next, ok := s.WithInt(p, int(f.Amount)); ok {
			s = next
		}
	}
	return s
}

func isSword(kind registry.ItemKind) bool {
	switch kind {
	case registry.ItemKindWoodenSword, registry.ItemKindStoneSword, registry.ItemKindIronSword,
		registry.ItemKindGoldenSword, registry.ItemKindDiamondSword, registry.ItemKindNetheriteSword,
		registry.ItemKindCopperSword:
		return true
	}
	return false
}
