// Package particle is the wire form of particles, as azalea-registry's
// Particle: a particle kind, then the options of the kinds that have them.
package particle

import (
	"reflect"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/registry"
)

// Particle is a particle kind and its options. Data is nil for the kinds
// that have none; otherwise it has the type DataFor gives.
type Particle struct {
	Kind registry.ParticleKind
	Data Data
}

// Data is one of BlockParticle, DustParticle, DustColorTransitionParticle,
// ColorParticle, PowerParticle, SpellParticle, ItemParticle,
// VibrationParticle, TrailParticle, SculkChargeParticle, ShriekParticle,
// GeyserParticle and GeyserBaseParticle.
type Data interface {
	writeData(w *buf.Writer)
}

type BlockParticle struct {
	BlockState block.State
}

type DustParticle struct {
	Color core.RgbColor
	Scale float32
}

type DustColorTransitionParticle struct {
	From  core.RgbColor
	To    core.RgbColor
	Scale float32
}

type ColorParticle struct {
	Color core.RgbColor
}

type PowerParticle struct {
	Power float32
}

type SpellParticle struct {
	Color core.RgbColor
	Power float32
}

type ItemParticle struct {
	Item item.ItemStackTemplate
}

type VibrationParticle struct {
	Position PositionSource
	Ticks    uint32
}

// PositionSource is a block position, or when IsEntity is set, an entity and
// a height above its feet.
type PositionSource struct {
	IsEntity bool
	Block    core.BlockPos
	EntityID int32
	YOffset  float32
}

type TrailParticle struct {
	Target   core.Vec3
	Color    core.RgbColor
	Duration int32
}

type SculkChargeParticle struct {
	Roll float32
}

type ShriekParticle struct {
	Delay int32
}

type GeyserParticle struct {
	WaterBlocks int32
}

type GeyserBaseParticle struct {
	WaterBlocks      int32
	BurstImpulseBase float32
}

// DataFor is a zero value of the options a particle kind has, or nil. It
// follows the option codecs vanilla 26.4.1's ParticleTypes registers, which
// have outgrown azalea's list.
func DataFor(k registry.ParticleKind) Data {
	switch k {
	case registry.ParticleKindBlock, registry.ParticleKindBlockMarker, registry.ParticleKindFallingDust,
		registry.ParticleKindDustPillar, registry.ParticleKindBlockCrumble:
		return BlockParticle{}
	case registry.ParticleKindGeyser, registry.ParticleKindGeyserPlume:
		return GeyserParticle{}
	case registry.ParticleKindGeyserBase, registry.ParticleKindGeyserPoof:
		return GeyserBaseParticle{}
	case registry.ParticleKindDust:
		return DustParticle{}
	case registry.ParticleKindDustColorTransition:
		return DustColorTransitionParticle{}
	case registry.ParticleKindEntityEffect, registry.ParticleKindTintedLeaves, registry.ParticleKindFlash:
		return ColorParticle{}
	case registry.ParticleKindDragonBreath, registry.ParticleKindCurrentDown, registry.ParticleKindBubbleColumnUp:
		return PowerParticle{}
	case registry.ParticleKindEffect, registry.ParticleKindInstantEffect:
		return SpellParticle{}
	case registry.ParticleKindTrail:
		return TrailParticle{}
	case registry.ParticleKindSculkCharge:
		return SculkChargeParticle{}
	case registry.ParticleKindItem:
		return ItemParticle{}
	case registry.ParticleKindVibration:
		return VibrationParticle{}
	case registry.ParticleKindShriek:
		return ShriekParticle{}
	}
	return nil
}

func readBlockState(r *buf.Reader) block.State {
	id := r.VarU32()
	s := block.State(id)
	if r.Err() == nil && !s.Valid() {
		r.Failf("unexpected enum variant %d", id)
		return 0
	}
	return s
}

func ReadPositionSource(r *buf.Reader) PositionSource {
	if r.VarInt() == 1 {
		return PositionSource{IsEntity: true, EntityID: r.VarInt(), YOffset: r.F32()}
	}
	return PositionSource{Block: core.ReadBlockPos(r)}
}

func WritePositionSource(w *buf.Writer, p PositionSource) {
	if p.IsEntity {
		w.VarInt(1)
		w.VarInt(p.EntityID)
		w.F32(p.YOffset)
		return
	}
	w.VarInt(0)
	core.WriteBlockPos(w, p.Block)
}

func readData(r *buf.Reader, k registry.ParticleKind) Data {
	switch DataFor(k).(type) {
	case BlockParticle:
		return BlockParticle{readBlockState(r)}
	case DustParticle:
		return DustParticle{core.ReadRgbColor(r), r.F32()}
	case DustColorTransitionParticle:
		return DustColorTransitionParticle{core.ReadRgbColor(r), core.ReadRgbColor(r), r.F32()}
	case ColorParticle:
		return ColorParticle{core.ReadRgbColor(r)}
	case PowerParticle:
		return PowerParticle{r.F32()}
	case SpellParticle:
		return SpellParticle{core.ReadRgbColor(r), r.F32()}
	case ItemParticle:
		return ItemParticle{item.ReadItemStackTemplate(r)}
	case VibrationParticle:
		return VibrationParticle{ReadPositionSource(r), r.VarU32()}
	case TrailParticle:
		return TrailParticle{core.ReadVec3(r), core.ReadRgbColor(r), r.VarInt()}
	case SculkChargeParticle:
		return SculkChargeParticle{r.F32()}
	case ShriekParticle:
		return ShriekParticle{r.VarInt()}
	case GeyserParticle:
		return GeyserParticle{r.I32()}
	case GeyserBaseParticle:
		return GeyserBaseParticle{r.I32(), r.F32()}
	}
	return nil
}

func (d BlockParticle) writeData(w *buf.Writer) { w.VarU32(uint32(d.BlockState)) }

func (d DustParticle) writeData(w *buf.Writer) {
	core.WriteRgbColor(w, d.Color)
	w.F32(d.Scale)
}

func (d DustColorTransitionParticle) writeData(w *buf.Writer) {
	core.WriteRgbColor(w, d.From)
	core.WriteRgbColor(w, d.To)
	w.F32(d.Scale)
}

func (d ColorParticle) writeData(w *buf.Writer) { core.WriteRgbColor(w, d.Color) }

func (d PowerParticle) writeData(w *buf.Writer) { w.F32(d.Power) }

func (d SpellParticle) writeData(w *buf.Writer) {
	core.WriteRgbColor(w, d.Color)
	w.F32(d.Power)
}

func (d ItemParticle) writeData(w *buf.Writer) { item.WriteItemStackTemplate(w, d.Item) }

func (d TrailParticle) writeData(w *buf.Writer) {
	core.WriteVec3(w, d.Target)
	core.WriteRgbColor(w, d.Color)
	w.VarInt(d.Duration)
}

func (d VibrationParticle) writeData(w *buf.Writer) {
	WritePositionSource(w, d.Position)
	w.VarU32(d.Ticks)
}

func (d SculkChargeParticle) writeData(w *buf.Writer) { w.F32(d.Roll) }

func (d ShriekParticle) writeData(w *buf.Writer) { w.VarInt(d.Delay) }

func (d GeyserParticle) writeData(w *buf.Writer) { w.I32(d.WaterBlocks) }

func (d GeyserBaseParticle) writeData(w *buf.Writer) {
	w.I32(d.WaterBlocks)
	w.F32(d.BurstImpulseBase)
}

// ReadParticle reads a VarInt kind, where an unknown one reads as
// AngryVillager as azalea's derived enum read does, then the kind's options.
func ReadParticle(r *buf.Reader) Particle {
	k := registry.Read[registry.ParticleKind](r)
	if !r.Enter() {
		r.Leave()
		return Particle{}
	}
	defer r.Leave()
	p := Particle{Kind: k, Data: readData(r, k)}
	if r.Err() != nil {
		return Particle{}
	}
	return p
}

// WriteParticle writes p's kind and options. Options of the wrong type for
// the kind are an error; missing ones are written as zero.
func WriteParticle(w *buf.Writer, p Particle) {
	registry.Write(w, p.Kind)
	want := DataFor(p.Kind)
	d := p.Data
	if d == nil {
		d = want
	}
	if want == nil {
		if d != nil {
			w.Failf("particle %s takes no options, got %T", p.Kind, d)
		}
		return
	}
	if reflect.TypeOf(d) != reflect.TypeOf(want) {
		w.Failf("particle %s takes %T, got %T", p.Kind, want, d)
		return
	}
	d.writeData(w)
}
