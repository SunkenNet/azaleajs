package inventory

import "azaleajs/internal/registry"

// Tier is the material of a tool.
type Tier uint8

const (
	TierWood Tier = iota
	TierStone
	TierIron
	TierDiamond
	TierGold
	TierNetherite
)

// Level is the mining level; gold is the same as wood.
func (t Tier) Level() uint8 { return [...]uint8{0, 1, 2, 3, 0, 4}[t] }

func (t Tier) Speed() float32 { return [...]float32{2, 4, 6, 8, 12, 9}[t] }

// ItemTier is the tier of a pickaxe, shovel, axe, hoe or sword.
func ItemTier(kind registry.ItemKind) (Tier, bool) {
	switch kind {
	case registry.ItemKindWoodenPickaxe, registry.ItemKindWoodenShovel, registry.ItemKindWoodenAxe,
		registry.ItemKindWoodenHoe, registry.ItemKindWoodenSword:
		return TierWood, true
	case registry.ItemKindStonePickaxe, registry.ItemKindStoneShovel, registry.ItemKindStoneAxe,
		registry.ItemKindStoneHoe, registry.ItemKindStoneSword:
		return TierStone, true
	case registry.ItemKindIronPickaxe, registry.ItemKindIronShovel, registry.ItemKindIronAxe,
		registry.ItemKindIronHoe, registry.ItemKindIronSword:
		return TierIron, true
	case registry.ItemKindDiamondPickaxe, registry.ItemKindDiamondShovel, registry.ItemKindDiamondAxe,
		registry.ItemKindDiamondHoe, registry.ItemKindDiamondSword:
		return TierDiamond, true
	case registry.ItemKindGoldenPickaxe, registry.ItemKindGoldenShovel, registry.ItemKindGoldenAxe,
		registry.ItemKindGoldenHoe, registry.ItemKindGoldenSword:
		return TierGold, true
	case registry.ItemKindNetheritePickaxe, registry.ItemKindNetheriteShovel, registry.ItemKindNetheriteAxe,
		registry.ItemKindNetheriteHoe, registry.ItemKindNetheriteSword:
		return TierNetherite, true
	}
	return 0, false
}
