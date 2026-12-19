package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundHurtAnimation struct {
	EntityID core.MinecraftEntityID
	Yaw      float32
}

func (*ClientboundHurtAnimation) ID() int32 { return packetid.PlayClientboundHurtAnimation }

func (*ClientboundHurtAnimation) clientboundPacket() {}

func (p *ClientboundHurtAnimation) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Yaw = r.F32()
}

func (p *ClientboundHurtAnimation) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	w.F32(p.Yaw)
}
