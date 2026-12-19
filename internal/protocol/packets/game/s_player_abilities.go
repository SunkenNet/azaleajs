package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundPlayerAbilities struct {
	IsFlying bool
}

func (*ServerboundPlayerAbilities) ID() int32 { return packetid.PlayServerboundPlayerAbilities }

func (*ServerboundPlayerAbilities) serverboundPacket() {}

// Read reads two flag bits, of which only the second, flying, means
// anything.
func (p *ServerboundPlayerAbilities) Read(r *buf.Reader) {
	set := core.ReadFixedBitSet(r, 2)
	p.IsFlying = set.Index(1)
}

func (p *ServerboundPlayerAbilities) Write(w *buf.Writer) {
	common.WriteFlags(w, false, p.IsFlying)
}
