package item

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/registry"
)

// ConsumeEffect is one of ApplyEffects, RemoveEffects, ClearAllEffects,
// TeleportRandomly and PlaySound.
type ConsumeEffect interface {
	ConsumeEffectKind() registry.ConsumeEffectKind
	writeConsumeEffect(w *buf.Writer)
}

type ApplyEffects struct {
	Effects     []MobEffectInstance `codec:"effects,optional"`
	Probability float32             `codec:"probability,optional"`
}

type RemoveEffects struct {
	Effects registry.HolderSet[registry.MobEffect] `codec:"effects,optional"`
}

type ClearAllEffects struct{}

type TeleportRandomly struct {
	Diameter float32 `codec:"diameter,optional"`
}

type PlaySound struct {
	Sound registry.SoundEvent `codec:"sound"`
}

func (ApplyEffects) ConsumeEffectKind() registry.ConsumeEffectKind {
	return registry.ConsumeEffectKindApplyEffects
}
func (RemoveEffects) ConsumeEffectKind() registry.ConsumeEffectKind {
	return registry.ConsumeEffectKindRemoveEffects
}
func (ClearAllEffects) ConsumeEffectKind() registry.ConsumeEffectKind {
	return registry.ConsumeEffectKindClearAllEffects
}
func (TeleportRandomly) ConsumeEffectKind() registry.ConsumeEffectKind {
	return registry.ConsumeEffectKindTeleportRandomly
}
func (PlaySound) ConsumeEffectKind() registry.ConsumeEffectKind {
	return registry.ConsumeEffectKindPlaySound
}

// The vanilla codec's missing fields; azalea's Default gives zero, but its
// default components generator fills these in.
func (e *ApplyEffects) initCodecDefaults()     { e.Probability = 1 }
func (e *TeleportRandomly) initCodecDefaults() { e.Diameter = 16 }

func (e ApplyEffects) writeConsumeEffect(w *buf.Writer) {
	buf.WriteList(w, e.Effects, WriteMobEffectInstance)
	w.F32(e.Probability)
}

func (e RemoveEffects) writeConsumeEffect(w *buf.Writer) {
	registry.WriteRegistryHolderSet(w, e.Effects)
}

func (ClearAllEffects) writeConsumeEffect(*buf.Writer) {}

func (e TeleportRandomly) writeConsumeEffect(w *buf.Writer) { w.F32(e.Diameter) }

func (e PlaySound) writeConsumeEffect(w *buf.Writer) { registry.Write(w, e.Sound) }

// ReadConsumeEffect reads a VarInt variant, where an unknown one reads as
// ApplyEffects, then its fields.
func ReadConsumeEffect(r *buf.Reader) ConsumeEffect {
	switch readEnum[registry.ConsumeEffectKind](r, registry.NumConsumeEffectKind) {
	case registry.ConsumeEffectKindRemoveEffects:
		return RemoveEffects{registry.ReadRegistryHolderSet[registry.MobEffect](r)}
	case registry.ConsumeEffectKindClearAllEffects:
		return ClearAllEffects{}
	case registry.ConsumeEffectKindTeleportRandomly:
		return TeleportRandomly{r.F32()}
	case registry.ConsumeEffectKindPlaySound:
		return PlaySound{registry.Read[registry.SoundEvent](r)}
	default:
		return ApplyEffects{Effects: buf.List(r, ReadMobEffectInstance), Probability: r.F32()}
	}
}

func WriteConsumeEffect(w *buf.Writer, e ConsumeEffect) {
	writeEnum(w, e.ConsumeEffectKind())
	e.writeConsumeEffect(w)
}
