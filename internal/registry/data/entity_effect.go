package data

import (
	"fmt"

	"azaleajs/internal/core"
	"azaleajs/internal/core/codec"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
)

// EntityEffect is something an enchantment does to an entity or around it.
type EntityEffect interface {
	Kind() registry.EnchantmentEntityEffectKind
}

type EntityAllOf struct{ Effects []EntityEffect }

type ApplyMobEffect struct {
	ToApply      registry.HolderSet[registry.MobEffect]
	MinDuration  LevelBasedValue
	MaxDuration  LevelBasedValue
	MinAmplifier LevelBasedValue
	MaxAmplifier LevelBasedValue
}

type ChangeItemDamage struct{ Amount LevelBasedValue }

type DamageEntity struct {
	MinDamage  LevelBasedValue
	MaxDamage  LevelBasedValue
	DamageType core.Identifier
}

type Explode struct {
	AttributeToUser     bool
	DamageType          *DamageKind
	KnockbackMultiplier LevelBasedValue
	ImmuneBlocks        registry.HolderSet[registry.BlockKind]
	Offset              core.Vec3
	Radius              LevelBasedValue
	CreateFire          bool
	BlockInteraction    ExplosionInteraction
	SmallParticle       *Particle
	LargeParticle       *Particle
	BlockParticles      []ExplosionParticleInfo
	Sound               *registry.SoundEvent
}

type ExplosionInteraction uint8

const (
	ExplosionInteractionNone ExplosionInteraction = iota
	ExplosionInteractionBlock
	ExplosionInteractionMob
	ExplosionInteractionTnt
	ExplosionInteractionTrigger
)

type ExplosionParticleInfo struct {
	Particle Particle
	Scaling  float32
	Speed    float32
}

type Ignite struct{ Duration LevelBasedValue }

type ApplyImpulse struct {
	Direction       core.Vec3
	CoordinateScale core.Vec3
	Magnitude       LevelBasedValue
}

type ApplyExhaustion struct{ Amount LevelBasedValue }

type PlaySound struct {
	Sound  []registry.Holder[registry.SoundEvent, core.CustomSound]
	Volume FloatProvider
	Pitch  FloatProvider
}

type ReplaceBlock struct {
	Offset           core.Vec3i
	BlockState       BlockStateProvider
	Predicate        BlockPredicate
	TriggerGameEvent *registry.GameEvent
}

type ReplaceDisk struct {
	Radius           LevelBasedValue
	Height           LevelBasedValue
	Offset           core.Vec3i
	Predicate        BlockPredicate
	BlockState       BlockStateProvider
	TriggerGameEvent *registry.GameEvent
}

type RunFunction struct{ Function core.Identifier }

type SetBlockProperties struct {
	Properties       map[string]string
	Offset           *core.Vec3i
	TriggerGameEvent *registry.GameEvent
}

type SpawnParticles struct {
	Particle           Particle
	HorizontalPosition SpawnParticlesPosition
	VerticalPosition   SpawnParticlesPosition
	HorizontalVelocity SpawnParticlesVelocity
	VerticalVelocity   SpawnParticlesVelocity
	Speed              FloatProvider
}

type SpawnParticlesPosition struct {
	Type   core.Identifier
	Offset *float32
	Scale  *float32
}

type SpawnParticlesVelocity struct {
	MovementScale float32
	Base          FloatProvider
}

type SummonEntity struct {
	Entity   registry.HolderSet[registry.EntityKind]
	JoinTeam *bool
}

// BlockPredicate and BlockStateProvider are unimplemented in azalea: any map
// is accepted and nothing kept.
type (
	BlockPredicate     struct{}
	BlockStateProvider struct{}
)

func (EntityAllOf) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindAllOf
}

func (ApplyMobEffect) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindApplyMobEffect
}

func (ChangeItemDamage) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindChangeItemDamage
}

func (DamageEntity) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindDamageEntity
}

func (Explode) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindExplode
}

func (Ignite) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindIgnite
}

func (ApplyImpulse) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindApplyImpulse
}

func (ApplyExhaustion) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindApplyExhaustion
}

func (PlaySound) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindPlaySound
}

func (ReplaceBlock) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindReplaceBlock
}

func (ReplaceDisk) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindReplaceDisk
}

func (RunFunction) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindRunFunction
}

func (SetBlockProperties) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindSetBlockProperties
}

func (SpawnParticles) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindSpawnParticles
}

func (SummonEntity) Kind() registry.EnchantmentEntityEffectKind {
	return registry.EnchantmentEntityEffectKindSummonEntity
}

var (
	decodeEntityEffectKind       = codec.Registry(registry.EnchantmentEntityEffectKindByName)
	decodeExplosionInteraction   = snakeCase[ExplosionInteraction]("none", "block", "mob", "tnt", "trigger")
	decodeSoundHolders           = codec.CompactList(registry.DecodeHolder(registry.SoundEventByName, decodeCustomSound))
	decodeExplosionParticleInfos = codec.ListOf(decodeExplosionParticleInfo)
)

func decodeBlockPredicate(tag nbt.Tag, ctx codec.Ctx) (BlockPredicate, error) {
	_, err := decodeAnyMap(tag, ctx)
	return BlockPredicate{}, err
}

func decodeBlockStateProvider(tag nbt.Tag, ctx codec.Ctx) (BlockStateProvider, error) {
	_, err := decodeAnyMap(tag, ctx)
	return BlockStateProvider{}, err
}

func level(dst *LevelBasedValue) func(nbt.Tag, codec.Ctx) error {
	return codec.Into(dst, DecodeLevelBasedValue)
}

// DecodeEntityEffect reads an entity effect tagged by "type".
func DecodeEntityEffect(tag nbt.Tag, ctx codec.Ctx) (EntityEffect, error) {
	kind, err := codec.Tagged(tag, ctx, "type", decodeEntityEffectKind)
	if err != nil {
		return nil, err
	}
	switch kind {
	case registry.EnchantmentEntityEffectKindAllOf:
		var v EntityAllOf
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("effects", codec.Into(&v.Effects, codec.ListOf(DecodeEntityEffect))))
	case registry.EnchantmentEntityEffectKindApplyMobEffect:
		var v ApplyMobEffect
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("to_apply", codec.Into(&v.ToApply, decodeMobEffects)),
			codec.Required("min_duration", level(&v.MinDuration)),
			codec.Required("max_duration", level(&v.MaxDuration)),
			codec.Required("min_amplifier", level(&v.MinAmplifier)),
			codec.Required("max_amplifier", level(&v.MaxAmplifier)))
	case registry.EnchantmentEntityEffectKindChangeItemDamage:
		var v ChangeItemDamage
		return decodeVariant(&v, tag, ctx, false, codec.Required("amount", level(&v.Amount)))
	case registry.EnchantmentEntityEffectKindDamageEntity:
		var v DamageEntity
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("min_damage", level(&v.MinDamage)),
			codec.Required("max_damage", level(&v.MaxDamage)),
			codec.Required("damage_type", codec.Into(&v.DamageType, codec.Identifier)))
	case registry.EnchantmentEntityEffectKindExplode:
		var v Explode
		return decodeVariant(&v, tag, ctx, false,
			codec.Optional("attribute_to_user", codec.Into(&v.AttributeToUser, codec.Bool)),
			codec.Optional("damage_type", codec.IntoPointer(&v.DamageType, Decode[DamageKind])),
			codec.Optional("knockback_multiplier", level(&v.KnockbackMultiplier)),
			codec.Optional("immune_blocks", codec.Into(&v.ImmuneBlocks, decodeBlockKinds)),
			codec.Optional("offset", codec.Into(&v.Offset, decodeVec3)),
			codec.Required("radius", level(&v.Radius)),
			codec.Optional("create_fire", codec.Into(&v.CreateFire, codec.Bool)),
			codec.Required("block_interaction", codec.Into(&v.BlockInteraction, decodeExplosionInteraction)),
			codec.Optional("small_particle", codec.IntoPointer(&v.SmallParticle, DecodeParticle)),
			codec.Optional("large_particle", codec.IntoPointer(&v.LargeParticle, DecodeParticle)),
			codec.Optional("block_particles", codec.Into(&v.BlockParticles, decodeExplosionParticleInfos)),
			codec.Optional("sound", codec.IntoPointer(&v.Sound, decodeSoundEvent)))
	case registry.EnchantmentEntityEffectKindIgnite:
		var v Ignite
		return decodeVariant(&v, tag, ctx, false, codec.Required("duration", level(&v.Duration)))
	case registry.EnchantmentEntityEffectKindApplyImpulse:
		var v ApplyImpulse
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("direction", codec.Into(&v.Direction, decodeVec3)),
			codec.Required("coordinate_scale", codec.Into(&v.CoordinateScale, decodeVec3)),
			codec.Required("magnitude", level(&v.Magnitude)))
	case registry.EnchantmentEntityEffectKindApplyExhaustion:
		var v ApplyExhaustion
		return decodeVariant(&v, tag, ctx, false, codec.Required("amount", level(&v.Amount)))
	case registry.EnchantmentEntityEffectKindPlaySound:
		var v PlaySound
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("sound", codec.Into(&v.Sound, decodeSoundHolders)),
			codec.Required("volume", codec.Into(&v.Volume, DecodeFloatProvider)),
			codec.Required("pitch", codec.Into(&v.Pitch, DecodeFloatProvider)))
	case registry.EnchantmentEntityEffectKindReplaceBlock:
		var v ReplaceBlock
		return decodeVariant(&v, tag, ctx, false,
			codec.Optional("offset", codec.Into(&v.Offset, decodeVec3i)),
			codec.Optional("predicate", codec.Into(&v.Predicate, decodeBlockPredicate)),
			codec.Required("block_state", codec.Into(&v.BlockState, decodeBlockStateProvider)),
			codec.Optional("trigger_game_event", codec.IntoPointer(&v.TriggerGameEvent, decodeGameEvent)))
	case registry.EnchantmentEntityEffectKindReplaceDisk:
		var v ReplaceDisk
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("radius", level(&v.Radius)),
			codec.Required("height", level(&v.Height)),
			codec.Optional("offset", codec.Into(&v.Offset, decodeVec3i)),
			codec.Optional("predicate", codec.Into(&v.Predicate, decodeBlockPredicate)),
			codec.Required("block_state", codec.Into(&v.BlockState, decodeBlockStateProvider)),
			codec.Optional("trigger_game_event", codec.IntoPointer(&v.TriggerGameEvent, decodeGameEvent)))
	case registry.EnchantmentEntityEffectKindRunFunction:
		var v RunFunction
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("function", codec.Into(&v.Function, codec.Identifier)))
	case registry.EnchantmentEntityEffectKindSetBlockProperties:
		var v SetBlockProperties
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("properties", codec.Into(&v.Properties, decodeStringMap)),
			codec.Optional("offset", codec.IntoPointer(&v.Offset, decodeVec3i)),
			codec.Optional("trigger_game_event", codec.IntoPointer(&v.TriggerGameEvent, decodeGameEvent)))
	case registry.EnchantmentEntityEffectKindSpawnParticles:
		var v SpawnParticles
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("particle", codec.Into(&v.Particle, DecodeParticle)),
			codec.Required("horizontal_position", codec.Into(&v.HorizontalPosition, decodeSpawnParticlesPosition)),
			codec.Required("vertical_position", codec.Into(&v.VerticalPosition, decodeSpawnParticlesPosition)),
			codec.Required("horizontal_velocity", codec.Into(&v.HorizontalVelocity, decodeSpawnParticlesVelocity)),
			codec.Required("vertical_velocity", codec.Into(&v.VerticalVelocity, decodeSpawnParticlesVelocity)),
			codec.Optional("speed", codec.Into(&v.Speed, DecodeFloatProvider)))
	case registry.EnchantmentEntityEffectKindSummonEntity:
		var v SummonEntity
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("entity", codec.Into(&v.Entity, decodeEntityKinds)),
			codec.Optional("join_team", codec.IntoPointer(&v.JoinTeam, codec.Bool)))
	}
	return nil, fmt.Errorf("unsupported entity effect type %s", kind)
}

func decodeExplosionParticleInfo(tag nbt.Tag, ctx codec.Ctx) (ExplosionParticleInfo, error) {
	out := ExplosionParticleInfo{Scaling: 1, Speed: 1}
	return decodeStruct(&out, tag, ctx,
		codec.Required("particle", codec.Into(&out.Particle, DecodeParticle)),
		codec.Optional("scaling", codec.Into(&out.Scaling, codec.Float32)),
		codec.Optional("speed", codec.Into(&out.Speed, codec.Float32)))
}

func decodeSpawnParticlesPosition(tag nbt.Tag, ctx codec.Ctx) (SpawnParticlesPosition, error) {
	var out SpawnParticlesPosition
	return decodeStruct(&out, tag, ctx,
		codec.Required("type", codec.Into(&out.Type, codec.Identifier)),
		codec.Optional("offset", codec.IntoPointer(&out.Offset, codec.Float32)),
		codec.Optional("scale", codec.IntoPointer(&out.Scale, codec.Float32)))
}

// decodeSpawnParticlesVelocity leaves an absent base as the constant 0.
func decodeSpawnParticlesVelocity(tag nbt.Tag, ctx codec.Ctx) (SpawnParticlesVelocity, error) {
	out := SpawnParticlesVelocity{Base: ConstantFloat(0)}
	return decodeStruct(&out, tag, ctx,
		codec.Optional("movement_scale", codec.Into(&out.MovementScale, codec.Float32)),
		codec.Optional("base", codec.Into(&out.Base, DecodeFloatProvider)))
}
