package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetEntityLink struct {
	SourceID core.MinecraftEntityID
	DestID   core.MinecraftEntityID
}

func (*ClientboundSetEntityLink) ID() int32 { return packetid.PlayClientboundSetEntityLink }

func (*ClientboundSetEntityLink) clientboundPacket() {}

func (p *ClientboundSetEntityLink) Read(r *buf.Reader) {
	p.SourceID = core.ReadMinecraftEntityID(r)
	p.DestID = core.ReadMinecraftEntityID(r)
}

func (p *ClientboundSetEntityLink) Write(w *buf.Writer) {
	core.WriteMinecraftEntityID(w, p.SourceID)
	core.WriteMinecraftEntityID(w, p.DestID)
}
