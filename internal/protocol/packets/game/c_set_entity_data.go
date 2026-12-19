package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetEntityData struct {
	EntityID    core.MinecraftEntityID
	PackedItems entity.MetadataItems
}

func (*ClientboundSetEntityData) ID() int32 { return packetid.PlayClientboundSetEntityData }

func (*ClientboundSetEntityData) clientboundPacket() {}

func (p *ClientboundSetEntityData) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.PackedItems = entity.ReadMetadataItems(r)
}

func (p *ClientboundSetEntityData) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	entity.WriteMetadataItems(w, p.PackedItems)
}
