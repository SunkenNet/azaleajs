package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundEntityEvent struct {
	EntityID core.MinecraftEntityID
	EventID  uint8
}

func (*ClientboundEntityEvent) ID() int32 { return packetid.PlayClientboundEntityEvent }

func (*ClientboundEntityEvent) clientboundPacket() {}

func (p *ClientboundEntityEvent) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityID(r)
	p.EventID = r.U8()
}

func (p *ClientboundEntityEvent) Write(w *buf.Writer) {
	core.WriteMinecraftEntityID(w, p.EntityID)
	w.U8(p.EventID)
}
