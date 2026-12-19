package entity

import (
	"azaleajs/internal/block"
	"azaleajs/internal/item"
	"azaleajs/internal/registry"
)

// Miner is what the speed of breaking a block depends on: the held item,
// the entity's attributes and effects, whether its eyes are in water and
// whether it stands on the ground. Tags resolve the held tool's block tags;
// nil means VanillaBlockTags.
type Miner struct {
	Held        item.ItemStack
	Attributes  *Attributes
	Effects     ActiveEffects
	FluidOnEyes FluidKind
	OnGround    bool
	Tags        BlockTags
}

// MineProgress is the share of the block broken per tick; 1 or more breaks
// it at once, and ceil(1/progress) is the number of ticks it takes. Blocks
// that cannot be broken give 0.
func (m Miner) MineProgress(state block.State) float32 {
	destroyTime := state.Behavior().DestroyTime
	if destroyTime == -1 {
		return 0
	}
	divisor := float32(100)
	if HasCorrectToolForDrops(state, m.Held, m.Tags) {
		divisor = 30
	}
	return m.DestroySpeed(state.Block()) / destroyTime / divisor
}

// HasCorrectToolForDrops reports whether a block drops its items when
// broken with the held item: always, unless it requires the correct tool,
// and then when the item's first tool rule that names the block says so.
func HasCorrectToolForDrops(state block.State, held item.ItemStack, tags BlockTags) bool {
	if !state.Flags().Has(block.FlagRequiresCorrectToolForDrops) {
		return true
	}
	tool, ok := item.GetComponent[item.Tool](held)
	if !ok {
		return false
	}
	kind := state.Block()
	for _, rule := range tool.Rules {
		if rule.CorrectForDrops != nil && InHolderSet(rule.Blocks, kind, tags) {
			return *rule.CorrectForDrops
		}
	}
	return false
}

// DestroySpeed is Player.getDestroySpeed: the tool's speed for the block,
// plus mining efficiency when the tool helps, sped up by haste or conduit
// power, slowed by mining fatigue, times the block break speed attribute,
// times the submerged mining speed attribute when the eyes are in water,
// and a fifth of that off the ground. azalea leaves the water factor out
// (a TODO there); this follows the game.
func (m Miner) DestroySpeed(kind registry.BlockKind) float32 {
	speed := BaseDestroySpeed(kind, m.Held, m.Tags)
	attrs := m.Attributes
	if attrs == nil {
		attrs = &Attributes{}
	}
	if speed > 1 {
		speed += float32(attrs.Value(registry.AttributeMiningEfficiency))
	}
	if amplifier, ok := m.Effects.DigSpeedAmplifier(); ok {
		speed = float32(speed * (1 + float32(float32(amplifier+1)*0.2)))
	}
	if fatigue, ok := m.Effects.Level(registry.MobEffectMiningFatigue); ok {
		switch fatigue {
		case 0:
			speed = float32(speed * 0.3)
		case 1:
			speed = float32(speed * 0.09)
		case 2:
			speed = float32(speed * 0.0027)
		default:
			speed = float32(speed * 8.1e-4)
		}
	}
	speed = float32(speed * float32(attrs.Value(registry.AttributeBlockBreakSpeed)))
	if m.FluidOnEyes == FluidWater {
		speed = float32(speed * float32(attrs.Value(registry.AttributeSubmergedMiningSpeed)))
	}
	if !m.OnGround {
		speed /= 5
	}
	return speed
}

// BaseDestroySpeed is the held item's speed for a block: the first tool
// rule with a speed that names the block, the tool's default speed, or 1
// for an item that is not a tool.
func BaseDestroySpeed(kind registry.BlockKind, held item.ItemStack, tags BlockTags) float32 {
	tool, ok := item.GetComponent[item.Tool](held)
	if !ok {
		return 1
	}
	for _, rule := range tool.Rules {
		if rule.Speed != nil && InHolderSet(rule.Blocks, kind, tags) {
			return *rule.Speed
		}
	}
	return tool.DefaultMiningSpeed
}
