package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundPlayerAbilities struct {
	Flags        PlayerAbilitiesFlags
	FlyingSpeed  float32
	WalkingSpeed float32
}

func (*ClientboundPlayerAbilities) ID() int32 { return packetid.PlayClientboundPlayerAbilities }

func (*ClientboundPlayerAbilities) clientboundPacket() {}

func (p *ClientboundPlayerAbilities) Read(r *buf.Reader) {
	p.Flags = ReadPlayerAbilitiesFlags(r)
	p.FlyingSpeed = r.F32()
	p.WalkingSpeed = r.F32()
}

func (p *ClientboundPlayerAbilities) Write(w *buf.Writer) {
	WritePlayerAbilitiesFlags(w, p.Flags)
	w.F32(p.FlyingSpeed)
	w.F32(p.WalkingSpeed)
}

type PlayerAbilitiesFlags struct {
	Invulnerable bool
	Flying       bool
	CanFly       bool
	InstantBreak bool
}

func ReadPlayerAbilitiesFlags(r *buf.Reader) PlayerAbilitiesFlags {
	set := core.ReadFixedBitSet(r, 4)
	return PlayerAbilitiesFlags{
		Invulnerable: set.Index(0),
		Flying:       set.Index(1),
		CanFly:       set.Index(2),
		InstantBreak: set.Index(3),
	}
}

func WritePlayerAbilitiesFlags(w *buf.Writer, v PlayerAbilitiesFlags) {
	common.WriteFlags(w, v.Invulnerable, v.Flying, v.CanFly, v.InstantBreak)
}
