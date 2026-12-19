package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundRotateHead struct {
	EntityID core.MinecraftEntityID
	YHeadRot int8
}

func (*ClientboundRotateHead) ID() int32 { return packetid.PlayClientboundRotateHead }

func (*ClientboundRotateHead) clientboundPacket() {}

func (p *ClientboundRotateHead) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.YHeadRot = r.I8()
}

func (p *ClientboundRotateHead) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	w.I8(p.YHeadRot)
}
