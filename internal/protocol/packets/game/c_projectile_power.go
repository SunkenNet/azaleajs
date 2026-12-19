package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundProjectilePower struct {
	EntityID          core.MinecraftEntityID
	AccelerationPower float64
}

func (*ClientboundProjectilePower) ID() int32 { return packetid.PlayClientboundProjectilePower }

func (*ClientboundProjectilePower) clientboundPacket() {}

func (p *ClientboundProjectilePower) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.AccelerationPower = r.F64()
}

func (p *ClientboundProjectilePower) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	w.F64(p.AccelerationPower)
}
