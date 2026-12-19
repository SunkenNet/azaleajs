package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

// ClientboundCooldown names a cooldown group, as vanilla 26.3 does: an item's
// use_cooldown group, or else the item's own id.
type ClientboundCooldown struct {
	CooldownGroup core.Identifier
	Duration      uint32
}

func (*ClientboundCooldown) ID() int32 { return packetid.PlayClientboundCooldown }

func (*ClientboundCooldown) clientboundPacket() {}

func (p *ClientboundCooldown) Read(r *buf.Reader) {
	p.CooldownGroup = core.ReadIdentifier(r)
	p.Duration = r.VarU32()
}

func (p *ClientboundCooldown) Write(w *buf.Writer) {
	core.WriteIdentifier(w, p.CooldownGroup)
	w.VarU32(p.Duration)
}
