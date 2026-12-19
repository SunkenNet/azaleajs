package data

import (
	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/core/codec"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
)

// Particle is a particle kind with the data that kind carries, if any.
type Particle struct {
	Kind registry.ParticleKind
	Data ParticleData
}

// ParticleData is one of BlockParticle, DustParticle,
// DustColorTransitionParticle, ColorParticle, ItemParticle,
// VibrationParticle, SculkChargeParticle, ShriekParticle, GeyserParticle and
// GeyserBaseParticle.
type ParticleData interface {
	particleData()
}

type BlockParticle struct{ BlockState block.State }

// DustParticle's scale is clamped between 0.01 and 4 where it is used.
type DustParticle struct {
	Color core.RgbColor
	Scale float32
}

type DustColorTransitionParticle struct {
	From, To core.RgbColor
	Scale    float32
}

type ColorParticle struct{ Color core.RgbColor }

// ItemParticle keeps its item stack as NBT.
type ItemParticle struct{ Item nbt.Tag }

// VibrationParticle's position is a block; the entity form never comes from
// NBT.
type VibrationParticle struct {
	Position core.BlockPos
	Ticks    uint32
}

type SculkChargeParticle struct{ Roll float32 }

type ShriekParticle struct{ Delay int32 }

type GeyserParticle struct{ WaterBlocks int32 }

type GeyserBaseParticle struct {
	WaterBlocks      int32
	BurstImpulseBase float32
}

func (BlockParticle) particleData()               {}
func (DustParticle) particleData()                {}
func (DustColorTransitionParticle) particleData() {}
func (ColorParticle) particleData()               {}
func (ItemParticle) particleData()                {}
func (VibrationParticle) particleData()           {}
func (SculkChargeParticle) particleData()         {}
func (ShriekParticle) particleData()              {}
func (GeyserParticle) particleData()              {}
func (GeyserBaseParticle) particleData()          {}

var decodeParticleKind = codec.Registry(registry.ParticleKindByName)

func decodeBlockState(tag nbt.Tag, ctx codec.Ctx) (block.State, error) {
	kind, err := decodeBlockKind(tag, ctx)
	return block.Default(kind), err
}

// DecodeParticle reads a particle tagged by "type"; kinds without data take
// no other key.
func DecodeParticle(tag nbt.Tag, ctx codec.Ctx) (Particle, error) {
	kind, err := codec.Tagged(tag, ctx, "type", decodeParticleKind)
	if err != nil {
		return Particle{}, err
	}
	data, err := decodeParticleData(kind, tag, ctx)
	if err != nil {
		return Particle{}, err
	}
	return Particle{Kind: kind, Data: data}, nil
}

func decodeParticleData(kind registry.ParticleKind, tag nbt.Tag, ctx codec.Ctx) (ParticleData, error) {
	switch kind {
	case registry.ParticleKindBlock, registry.ParticleKindBlockMarker, registry.ParticleKindFallingDust:
		var v BlockParticle
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("block_state", codec.Into(&v.BlockState, decodeBlockState)))
	case registry.ParticleKindDust:
		var v DustParticle
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("color", codec.Into(&v.Color, DecodeRgbColor)),
			codec.Required("scale", codec.Into(&v.Scale, codec.Float32)))
	case registry.ParticleKindDustColorTransition:
		var v DustColorTransitionParticle
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("from", codec.Into(&v.From, DecodeRgbColor)),
			codec.Required("to", codec.Into(&v.To, DecodeRgbColor)),
			codec.Required("scale", codec.Into(&v.Scale, codec.Float32)))
	case registry.ParticleKindEntityEffect:
		var v ColorParticle
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("color", codec.Into(&v.Color, DecodeRgbColor)))
	case registry.ParticleKindItem:
		var v ItemParticle
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("item", codec.Into(&v.Item, codec.Convert)))
	case registry.ParticleKindVibration:
		var v VibrationParticle
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("position", codec.Into(&v.Position, decodeBlockPos)),
			codec.Required("ticks", codec.Into(&v.Ticks, codec.Uint32)))
	case registry.ParticleKindSculkCharge:
		var v SculkChargeParticle
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("roll", codec.Into(&v.Roll, codec.Float32)))
	case registry.ParticleKindShriek:
		var v ShriekParticle
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("delay", codec.Into(&v.Delay, codec.Int32)))
	case registry.ParticleKindGeyser, registry.ParticleKindGeyserPlume:
		var v GeyserParticle
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("water_blocks", codec.Into(&v.WaterBlocks, codec.Int32)))
	case registry.ParticleKindGeyserBase, registry.ParticleKindGeyserPoof:
		var v GeyserBaseParticle
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("water_blocks", codec.Into(&v.WaterBlocks, codec.Int32)),
			codec.Required("burst_impulse_base", codec.Into(&v.BurstImpulseBase, codec.Float32)))
	}
	_, err := decodeVariant(new(struct{}), tag, ctx, false)
	return nil, err
}
