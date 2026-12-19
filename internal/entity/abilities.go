package entity

import (
	"math"

	"azaleajs/internal/buf"
	"azaleajs/internal/core"
)

// PlayerAbilities is what the local player may do.
type PlayerAbilities struct {
	Invulnerable bool
	Flying       bool
	CanFly       bool
	// InstantBreak is creative mode's instant block breaking.
	InstantBreak bool
	FlyingSpeed  float32
	WalkingSpeed float32
}

// ReadPlayerAbilities reads the body of the player_abilities packet, which
// azalea keeps as ClientboundPlayerAbilities: a flags byte (bits 0 to 3 in
// field order, as FixedBitSet<4>), then the two speeds.
func ReadPlayerAbilities(r *buf.Reader) PlayerAbilities {
	flags := r.U8()
	return PlayerAbilities{
		Invulnerable: flags&1 != 0,
		Flying:       flags&2 != 0,
		CanFly:       flags&4 != 0,
		InstantBreak: flags&8 != 0,
		FlyingSpeed:  r.F32(),
		WalkingSpeed: r.F32(),
	}
}

func WritePlayerAbilities(w *buf.Writer, a PlayerAbilities) {
	w.U8(packBits(a.Invulnerable, a.Flying, a.CanFly, a.InstantBreak))
	w.F32(a.FlyingSpeed)
	w.F32(a.WalkingSpeed)
}

// VecDeltaCodec turns positions into the deltas, in 1/4096 of a block, that
// move_entity packets carry, relative to a base position.
type VecDeltaCodec struct {
	base core.Vec3
}

// packBits sets bit i of the byte when bits[i] is true.
func packBits(bits ...bool) uint8 {
	var b uint8
	for i, set := range bits {
		if set {
			b |= 1 << i
		}
	}
	return b
}

func NewVecDeltaCodec(base core.Vec3) VecDeltaCodec { return VecDeltaCodec{base} }

func encodeDelta(v float64) int64 { return int64(math.Round(float64(v * 4096))) }

func decodeDelta(v int64) float64 { return float64(v) / 4096 }

// Decode is the position a delta moves to. An axis with no delta keeps the
// base's value exactly.
func (c VecDeltaCodec) Decode(d core.PositionDelta8) core.Vec3 {
	if d.XA == 0 && d.YA == 0 && d.ZA == 0 {
		return c.base
	}
	axis := func(base float64, delta int16) float64 {
		if delta == 0 {
			return base
		}
		return decodeDelta(encodeDelta(base) + int64(delta))
	}
	return core.Vec3{X: axis(c.base.X, d.XA), Y: axis(c.base.Y, d.YA), Z: axis(c.base.Z, d.ZA)}
}

func (c VecDeltaCodec) EncodeX(pos core.Vec3) int64 {
	return encodeDelta(pos.X) - encodeDelta(c.base.X)
}
func (c VecDeltaCodec) EncodeY(pos core.Vec3) int64 {
	return encodeDelta(pos.Y) - encodeDelta(c.base.Y)
}
func (c VecDeltaCodec) EncodeZ(pos core.Vec3) int64 {
	return encodeDelta(pos.Z) - encodeDelta(c.base.Z)
}

func (c *VecDeltaCodec) SetBase(pos core.Vec3) { c.base = pos }

func (c VecDeltaCodec) Base() core.Vec3 { return c.base }
