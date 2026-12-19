package data

import (
	"fmt"

	"azaleajs/internal/core/codec"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
)

// ConditionalEffect is an effect that applies when its requirements, if any,
// hold.
type ConditionalEffect[T any] struct {
	Effect       T
	Requirements LootItemCondition
}

type TargetedConditionalEffect[T any] struct {
	Enchanted    EnchantmentTarget
	Affected     EnchantmentTarget
	Effect       T
	Requirements LootItemCondition
}

type EquipmentDropsEffect[T any] struct {
	Enchanted    NonDamageEnchantmentTarget
	Effect       T
	Requirements LootItemCondition
}

type EnchantmentTarget uint8

const (
	EnchantmentTargetAttacker EnchantmentTarget = iota
	EnchantmentTargetDamagingEntity
	EnchantmentTargetVictim
)

type NonDamageEnchantmentTarget uint8

const (
	NonDamageEnchantmentTargetAttacker NonDamageEnchantmentTarget = iota
	NonDamageEnchantmentTargetVictim
)

var (
	decodeEnchantmentTarget          = snakeCase[EnchantmentTarget]("attacker", "damaging_entity", "victim")
	decodeNonDamageEnchantmentTarget = snakeCase[NonDamageEnchantmentTarget]("attacker", "victim")
	decodeLootConditionKind          = codec.Registry(registry.LootConditionKindByName)
)

func decodeConditionalEffect[T any](effect codec.Decoder[T]) codec.Decoder[ConditionalEffect[T]] {
	return func(tag nbt.Tag, ctx codec.Ctx) (ConditionalEffect[T], error) {
		var out ConditionalEffect[T]
		return decodeStruct(&out, tag, ctx,
			codec.Required("effect", codec.Into(&out.Effect, effect)),
			codec.Optional("requirements", codec.Into(&out.Requirements, DecodeLootItemCondition)))
	}
}

func decodeTargetedConditionalEffect[T any](effect codec.Decoder[T]) codec.Decoder[TargetedConditionalEffect[T]] {
	return func(tag nbt.Tag, ctx codec.Ctx) (TargetedConditionalEffect[T], error) {
		var out TargetedConditionalEffect[T]
		return decodeStruct(&out, tag, ctx,
			codec.Required("enchanted", codec.Into(&out.Enchanted, decodeEnchantmentTarget)),
			codec.Required("affected", codec.Into(&out.Affected, decodeEnchantmentTarget)),
			codec.Required("effect", codec.Into(&out.Effect, effect)),
			codec.Optional("requirements", codec.Into(&out.Requirements, DecodeLootItemCondition)))
	}
}

func decodeEquipmentDropsEffect[T any](effect codec.Decoder[T]) codec.Decoder[EquipmentDropsEffect[T]] {
	return func(tag nbt.Tag, ctx codec.Ctx) (EquipmentDropsEffect[T], error) {
		var out EquipmentDropsEffect[T]
		return decodeStruct(&out, tag, ctx,
			codec.Required("enchanted", codec.Into(&out.Enchanted, decodeNonDamageEnchantmentTarget)),
			codec.Required("effect", codec.Into(&out.Effect, effect)),
			codec.Optional("requirements", codec.Into(&out.Requirements, DecodeLootItemCondition)))
	}
}

// LootItemCondition is a predicate. Only the inverting and combining
// conditions are decoded; the rest keep just their kind.
type LootItemCondition interface {
	Kind() registry.LootConditionKind
}

type (
	InvertedCondition struct{ Term LootItemCondition }
	AnyOfCondition    struct {
		Terms registry.HolderSet[LootItemCondition]
	}
	AllOfCondition struct {
		Terms registry.HolderSet[LootItemCondition]
	}
	OtherCondition struct{ Type registry.LootConditionKind }
)

func (InvertedCondition) Kind() registry.LootConditionKind { return registry.LootConditionKindInverted }
func (AnyOfCondition) Kind() registry.LootConditionKind    { return registry.LootConditionKindAnyOf }
func (AllOfCondition) Kind() registry.LootConditionKind    { return registry.LootConditionKindAllOf }
func (c OtherCondition) Kind() registry.LootConditionKind  { return c.Type }

func DecodeLootItemCondition(tag nbt.Tag, ctx codec.Ctx) (LootItemCondition, error) {
	kind, err := codec.Tagged(tag, ctx, "type", decodeLootConditionKind)
	if err != nil {
		return nil, err
	}
	terms := registry.DecodeHolderSet(DecodeLootItemCondition)
	switch kind {
	case registry.LootConditionKindInverted:
		var v InvertedCondition
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("term", codec.Into(&v.Term, DecodeLootItemCondition)))
	case registry.LootConditionKindAnyOf:
		var v AnyOfCondition
		return decodeVariant(&v, tag, ctx, false, codec.Required("terms", codec.Into(&v.Terms, terms)))
	case registry.LootConditionKindAllOf:
		var v AllOfCondition
		return decodeVariant(&v, tag, ctx, false, codec.Required("terms", codec.Into(&v.Terms, terms)))
	}
	if !kind.Valid() {
		return nil, fmt.Errorf("unsupported loot condition type %s", kind)
	}
	v := OtherCondition{Type: kind}
	return decodeVariant(&v, tag, ctx, true)
}

// EffectComponents is the list of effects of one kind an enchantment has:
// one of the slice types below.
type EffectComponents interface {
	effectComponents()
}

type (
	ConditionalValueEffects  []ConditionalEffect[ValueEffect]
	DamageImmunityEffects    []ConditionalEffect[struct{}]
	TargetedEntityEffects    []TargetedConditionalEffect[EntityEffect]
	ConditionalEntityEffects []ConditionalEffect[EntityEffect]
	AttributeEffects         []AttributeEffect
	EquipmentDropsEffects    []EquipmentDropsEffect[ValueEffect]
	LocationChangedEffects   []ConditionalEffect[LocationBasedEffect]
	ValueEffects             []ValueEffect
	CrossbowChargingSounds   [][]CrossbowChargingSound
	TridentSounds            [][]registry.SoundEvent
	// MarkerEffects is prevent_equipment_drop and prevent_armor_change, which
	// carry nothing; its length is how many were given.
	MarkerEffects []struct{}
)

// LocationBasedEffect is unimplemented in azalea: any map is accepted.
type LocationBasedEffect struct{}

type CrossbowChargingSound struct {
	Start *registry.SoundEvent
	Mid   *registry.SoundEvent
	End   *registry.SoundEvent
}

func (ConditionalValueEffects) effectComponents()  {}
func (DamageImmunityEffects) effectComponents()    {}
func (TargetedEntityEffects) effectComponents()    {}
func (ConditionalEntityEffects) effectComponents() {}
func (AttributeEffects) effectComponents()         {}
func (EquipmentDropsEffects) effectComponents()    {}
func (LocationChangedEffects) effectComponents()   {}
func (ValueEffects) effectComponents()             {}
func (CrossbowChargingSounds) effectComponents()   {}
func (TridentSounds) effectComponents()            {}
func (MarkerEffects) effectComponents()            {}

func compact[T any, S interface {
	~[]T
	EffectComponents
}](dec codec.Decoder[T]) codec.Decoder[EffectComponents] {
	list := codec.CompactList(dec)
	return func(tag nbt.Tag, ctx codec.Ctx) (EffectComponents, error) {
		v, err := list(tag, ctx)
		if err != nil {
			return nil, err
		}
		return S(v), nil
	}
}

func decodeLocationBasedEffect(tag nbt.Tag, ctx codec.Ctx) (LocationBasedEffect, error) {
	_, err := decodeAnyMap(tag, ctx)
	return LocationBasedEffect{}, err
}

func decodeCrossbowChargingSound(tag nbt.Tag, ctx codec.Ctx) (CrossbowChargingSound, error) {
	var out CrossbowChargingSound
	return decodeStruct(&out, tag, ctx,
		codec.Optional("start", codec.IntoPointer(&out.Start, decodeSoundEvent)),
		codec.Optional("mid", codec.IntoPointer(&out.Mid, decodeSoundEvent)),
		codec.Optional("end", codec.IntoPointer(&out.End, decodeSoundEvent)))
}

func decodeEmptyStruct(tag nbt.Tag, ctx codec.Ctx) (struct{}, error) {
	s := codec.Struct{}
	return struct{}{}, s.Decode(tag, ctx)
}

// DecodeEffectComponents reads the effects of one kind, each kind's list
// given either as one effect or a list of them.
func DecodeEffectComponents(kind registry.EnchantmentEffectComponentKind, tag nbt.Tag, ctx codec.Ctx) (EffectComponents, error) {
	switch kind {
	case registry.EnchantmentEffectComponentKindDamageProtection,
		registry.EnchantmentEffectComponentKindDamage,
		registry.EnchantmentEffectComponentKindSmashDamagePerFallenBlock,
		registry.EnchantmentEffectComponentKindKnockback,
		registry.EnchantmentEffectComponentKindArmorEffectiveness,
		registry.EnchantmentEffectComponentKindItemDamage,
		registry.EnchantmentEffectComponentKindAmmoUse,
		registry.EnchantmentEffectComponentKindProjectilePiercing,
		registry.EnchantmentEffectComponentKindProjectileSpread,
		registry.EnchantmentEffectComponentKindProjectileCount,
		registry.EnchantmentEffectComponentKindTridentReturnAcceleration,
		registry.EnchantmentEffectComponentKindFishingTimeReduction,
		registry.EnchantmentEffectComponentKindFishingLuckBonus,
		registry.EnchantmentEffectComponentKindBlockExperience,
		registry.EnchantmentEffectComponentKindMobExperience,
		registry.EnchantmentEffectComponentKindRepairWithXp:
		return compact[ConditionalEffect[ValueEffect], ConditionalValueEffects](decodeConditionalEffect(DecodeValueEffect))(tag, ctx)
	case registry.EnchantmentEffectComponentKindDamageImmunity:
		return compact[ConditionalEffect[struct{}], DamageImmunityEffects](decodeConditionalEffect(decodeEmptyStruct))(tag, ctx)
	case registry.EnchantmentEffectComponentKindPostAttack:
		return compact[TargetedConditionalEffect[EntityEffect], TargetedEntityEffects](decodeTargetedConditionalEffect(DecodeEntityEffect))(tag, ctx)
	case registry.EnchantmentEffectComponentKindPostPiercingAttack,
		registry.EnchantmentEffectComponentKindHitBlock,
		registry.EnchantmentEffectComponentKindTick,
		registry.EnchantmentEffectComponentKindProjectileSpawned:
		return compact[ConditionalEffect[EntityEffect], ConditionalEntityEffects](decodeConditionalEffect(DecodeEntityEffect))(tag, ctx)
	case registry.EnchantmentEffectComponentKindAttributes:
		return compact[AttributeEffect, AttributeEffects](DecodeAttributeEffect)(tag, ctx)
	case registry.EnchantmentEffectComponentKindEquipmentDrops:
		return compact[EquipmentDropsEffect[ValueEffect], EquipmentDropsEffects](decodeEquipmentDropsEffect(DecodeValueEffect))(tag, ctx)
	case registry.EnchantmentEffectComponentKindLocationChanged:
		return compact[ConditionalEffect[LocationBasedEffect], LocationChangedEffects](decodeConditionalEffect(decodeLocationBasedEffect))(tag, ctx)
	case registry.EnchantmentEffectComponentKindCrossbowChargeTime,
		registry.EnchantmentEffectComponentKindTridentSpinAttackStrength:
		return compact[ValueEffect, ValueEffects](DecodeValueEffect)(tag, ctx)
	case registry.EnchantmentEffectComponentKindCrossbowChargingSounds:
		return compact[[]CrossbowChargingSound, CrossbowChargingSounds](codec.ListOf(decodeCrossbowChargingSound))(tag, ctx)
	case registry.EnchantmentEffectComponentKindTridentSound:
		return compact[[]registry.SoundEvent, TridentSounds](codec.ListOf(decodeSoundEvent))(tag, ctx)
	case registry.EnchantmentEffectComponentKindPreventEquipmentDrop,
		registry.EnchantmentEffectComponentKindPreventArmorChange:
		return compact[struct{}, MarkerEffects](decodeAnyMap)(tag, ctx)
	}
	return nil, fmt.Errorf("unsupported enchantment effect component %s", kind)
}
