package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundPlayerCombatEnd struct {
	Duration uint32
}

func (*ClientboundPlayerCombatEnd) ID() int32 { return packetid.PlayClientboundPlayerCombatEnd }

func (*ClientboundPlayerCombatEnd) clientboundPacket() {}

func (p *ClientboundPlayerCombatEnd) Read(r *buf.Reader) {
	p.Duration = r.VarU32()
}

func (p *ClientboundPlayerCombatEnd) Write(w *buf.Writer) {
	w.VarU32(p.Duration)
}
