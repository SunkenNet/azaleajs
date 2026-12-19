package packettest

import (
	"reflect"

	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/inventory"
	"azaleajs/internal/item"
	"azaleajs/internal/particle"
	"azaleajs/internal/registry"
)

// particleKindsWithData are the particle kinds that carry options, so that
// every seed range reaches them.
var particleKindsWithData = func() []registry.ParticleKind {
	var kinds []registry.ParticleKind
	for k := range registry.ParticleKind(registry.NumParticleKind) {
		if particle.DataFor(k) != nil {
			kinds = append(kinds, k)
		}
	}
	return kinds
}()

func newParticle(seed int) particle.Particle {
	kind := registry.ParticleKind(seed % registry.NumParticleKind)
	if seed%2 == 0 {
		kind = particleKindsWithData[seed/2%len(particleKindsWithData)]
	}
	options := particle.DataFor(kind)
	if options == nil {
		return particle.Particle{Kind: kind}
	}
	v := reflect.New(reflect.TypeOf(options)).Elem()
	fill(v, seed, 1)
	return particle.Particle{Kind: kind, Data: v.Interface().(particle.Data)}
}

// newPatch sets one or two components and, on some seeds, removes a kind
// none of the set ones use, in the order the wire carries them.
func newPatch(seed int) item.DataComponentPatch {
	var entries []item.PatchEntry
	for i := range 1 + seed%2 {
		c := New[item.Component](seed + i)
		entries = append(entries, item.PatchEntry{Kind: c.Kind(), Value: c})
	}
	if seed%3 == 0 {
		entries = append(entries, item.PatchEntry{Kind: registry.DataComponentKindCustomData})
	}
	return item.NewDataComponentPatch(entries...)
}

func init() {
	RegisterHook(newParticle)
	RegisterHook(newPatch)
	RegisterFixup(func(p *particle.PositionSource, _ int) {
		if p.IsEntity {
			p.Block = core.BlockPos{}
		} else {
			p.EntityID, p.YOffset = 0, 0
		}
	})
	RegisterFixup(func(p *item.Profile, _ int) {
		if p.Full != nil {
			p.Partial = item.PartialProfile{}
		}
	})
	RegisterEnum(item.PlayerModelWide, item.PlayerModelSlim)
	RegisterEnum(core.AddValue, core.AddMultipliedBase, core.AddMultipliedTotal)
	RegisterEnum(item.SwingNone, item.SwingWhack, item.SwingStab)
	RegisterEnum(inventory.ClickPickup, inventory.ClickQuickMove, inventory.ClickSwap, inventory.ClickClone,
		inventory.ClickThrow, inventory.ClickQuickCraft, inventory.ClickPickupAll)
	RegisterEnum(entity.ArmLeft, entity.ArmRight)
	RegisterEnum(entity.ArmadilloIdle, entity.ArmadilloRolling, entity.ArmadilloScared)
	RegisterEnum(entity.CopperGolemIdle, entity.CopperGolemGettingItem, entity.CopperGolemGettingNoItem,
		entity.CopperGolemDroppingItem, entity.CopperGolemDroppingNoItem)
	RegisterEnum(entity.WeatheringCopperUnaffected, entity.WeatheringCopperExposed,
		entity.WeatheringCopperWeathered, entity.WeatheringCopperOxidized)
	RegisterVariants[item.Component](
		item.MaxStackSize{}, item.MaxDamage{}, item.Damage{}, item.Unbreakable{}, item.CustomName{},
		item.ItemName{}, item.ItemModel{}, item.Lore{}, item.RepairCost{}, item.EnchantmentGlintOverride{},
		item.Food{}, item.CustomModelData{},
	)
	RegisterVariants[entity.DataValue](
		entity.ByteValue(0), entity.IntValue(0), entity.LongValue(0), entity.FloatValue(0),
		entity.StringValue(""), entity.FormattedTextValue{}, entity.OptionalFormattedTextValue{},
		entity.ItemStackValue{}, entity.BooleanValue(false), entity.Rotations{}, entity.BlockPosValue{},
		entity.OptionalBlockPosValue{}, entity.DirectionValue(0), entity.OptionalLivingEntityReferenceValue{},
		entity.BlockStateValue(0), entity.OptionalBlockStateValue(0), entity.ParticleValue{},
		entity.ParticlesValue{}, entity.VillagerData{}, entity.OptionalUnsignedInt{}, entity.Pose(0),
		entity.CatVariantValue(0), entity.CatSoundVariantValue(0), entity.CowVariantValue(0),
		entity.CowSoundVariantValue(0), entity.WolfVariantValue(0), entity.WolfSoundVariantValue(0),
		entity.FrogVariantValue(0), entity.PigVariantValue(0), entity.PigSoundVariantValue(0),
		entity.ChickenVariantValue(0), entity.ChickenSoundVariantValue(0), entity.ZombieNautilusVariantValue(0),
		entity.OptionalGlobalPosValue{}, entity.PaintingVariantValue(0), entity.SnifferState(0),
		entity.ArmadilloState(0), entity.CopperGolemState(0), entity.WeatheringCopperState(0),
		entity.Vector3Value{}, entity.Quaternion{}, entity.ResolvableProfileValue{}, entity.HumanoidArm(0),
		entity.DyeColorValue(0),
	)
}
