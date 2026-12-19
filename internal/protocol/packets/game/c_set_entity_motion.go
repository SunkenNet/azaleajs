package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetEntityMotion struct {
	EntityID core.MinecraftEntityID
	Delta    core.LpVec3
}

func (*ClientboundSetEntityMotion) ID() int32 { return packetid.PlayClientboundSetEntityMotion }

func (*ClientboundSetEntityMotion) clientboundPacket() {}

func (p *ClientboundSetEntityMotion) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Delta = core.ReadLpVec3(r)
}

func (p *ClientboundSetEntityMotion) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	core.WriteLpVec3(w, p.Delta)
}
