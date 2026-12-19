package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundRemoveEntities struct {
	EntityIds []core.MinecraftEntityID
}

func (*ClientboundRemoveEntities) ID() int32 { return packetid.PlayClientboundRemoveEntities }

func (*ClientboundRemoveEntities) clientboundPacket() {}

func (p *ClientboundRemoveEntities) Read(r *buf.Reader) {
	p.EntityIds = buf.List(r, core.ReadMinecraftEntityIDVar)
}

func (p *ClientboundRemoveEntities) Write(w *buf.Writer) {
	buf.WriteList(w, p.EntityIds, core.WriteMinecraftEntityIDVar)
}
