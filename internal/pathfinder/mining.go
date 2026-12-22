package pathfinder

import (
	"math"
	"math/bits"

	"azaleajs/internal/block"
	"azaleajs/internal/entity"
	"azaleajs/internal/inventory"
	"azaleajs/internal/item"
	"azaleajs/internal/registry"
)

// MiningCache prices breaking blocks with the best tool in a hotbar. A nil
// menu means mining is not allowed, and every block costs infinity.
type MiningCache struct {
	// Most searches break only a handful of distinct states. Keep the
	// first four inline and use a map only for more varied terrain.
	states  [4]block.State
	prices  [4]float32
	used    int
	costs   map[block.State]float32
	menu    *inventory.Menu
	classes *[block.StateCount]uint8
}

func NewMiningCache(menu *inventory.Menu) *MiningCache {
	return &MiningCache{menu: menu, classes: stateClasses()}
}

func (c *MiningCache) class(state block.State) uint8 {
	if state >= block.StateCount {
		return 0
	}
	return c.classes[state]
}

func (c *MiningCache) CanMine() bool { return c.menu != nil }

// CostFor is the ticks it takes to break state, plus a penalty that breaks
// ties against mining.
func (c *MiningCache) CostFor(state block.State) float32 {
	if c.menu == nil {
		return float32(math.Inf(1))
	}
	for i := 0; i < c.used; i++ {
		if c.states[i] == state {
			return c.prices[i]
		}
	}
	if cost, ok := c.costs[state]; ok {
		return cost
	}
	best := BestToolInHotbarForBlock(state, c.menu)
	cost := 1 / best.PercentagePerTick
	cost += BlockBreakAdditionalPenalty
	if c.used < len(c.states) {
		c.states[c.used], c.prices[c.used] = state, cost
		c.used++
		return cost
	}
	if c.costs == nil {
		c.costs = map[block.State]float32{}
	}
	c.costs[state] = cost
	return cost
}

func (c *MiningCache) IsLiquid(state block.State) bool { return c.class(state)&classLiquid != 0 }

func (c *MiningCache) IsFallingBlock(state block.State) bool { return c.class(state)&classFalling != 0 }

// IsWaterlogged reports a state's waterlogged property, false without one.
func IsWaterlogged(state block.State) bool {
	v, _ := state.Bool(block.PropWaterlogged)
	return v
}

// BestToolResult is the hotbar index of the fastest tool for a block and how
// much of the block it breaks per tick.
type BestToolResult struct {
	Index             int
	PercentagePerTick float32
}

// BestToolInHotbarForBlock is azalea's auto_tool function for an entity on
// the ground, with dry eyes, default attributes and no effects.
func BestToolInHotbarForBlock(state block.State, menu *inventory.Menu) BestToolResult {
	// With no modifiers the miner uses the registry defaults, which match
	// a fresh player for both mining efficiency and block break speed.
	miner := entity.Miner{OnGround: true}
	return accurateBestToolInHotbarForBlock(state, menu, miner)
}

func accurateBestToolInHotbarForBlock(state block.State, menu *inventory.Menu, miner entity.Miner) BestToolResult {
	hotbar := menu.HotbarSlotsRange()
	slots := menu.Slots[hotbar.Start : hotbar.End+1]

	if kind := state.Block(); kind == registry.BlockKindWater || kind == registry.BlockKindLava {
		return BestToolResult{}
	}

	bestSpeed := float32(0)
	bestSlot := -1
	// All empty slots give the same bare-hand speed. Only the first
	// can win a tie. The second pass needs only the tools skipped here.
	var deferred uint16
	triedHand := false
	for i, stack := range slots {
		if stack.IsEmpty() {
			if triedHand {
				continue
			}
			triedHand = true
		} else if stack.Components.Has(registry.DataComponentKindDamage) {
			deferred |= 1 << i
			continue
		}
		miner.Held = stack
		if speed := miner.MineProgress(state); speed > bestSpeed {
			bestSlot, bestSpeed = i, speed
		}
	}
	for deferred != 0 {
		i := bits.TrailingZeros16(deferred)
		deferred &= deferred - 1
		miner.Held = slots[i]
		if speed := miner.MineProgress(state); speed > bestSpeed {
			bestSlot, bestSpeed = i, speed
		}
	}
	return BestToolResult{Index: max(bestSlot, 0), PercentagePerTick: bestSpeed}
}

// miningMenu is the bot's menu when mining is allowed, else nil.
func miningMenu(bot Bot, allow bool) *inventory.Menu {
	if !allow {
		return nil
	}
	return bot.Menu()
}

func cloneMenu(menu *inventory.Menu) *inventory.Menu {
	if menu == nil {
		return nil
	}
	return &inventory.Menu{IsPlayer: menu.IsPlayer, Kind: menu.Kind, Slots: append([]item.ItemStack(nil), menu.Slots...)}
}
