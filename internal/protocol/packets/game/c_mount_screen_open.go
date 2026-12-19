package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundMountScreenOpen struct {
	ContainerID      int32
	InventoryColumns uint32
	EntityID         core.MinecraftEntityID
}

func (*ClientboundMountScreenOpen) ID() int32 { return packetid.PlayClientboundMountScreenOpen }

func (*ClientboundMountScreenOpen) clientboundPacket() {}

func (p *ClientboundMountScreenOpen) Read(r *buf.Reader) {
	p.ContainerID = r.VarInt()
	p.InventoryColumns = r.VarU32()
	p.EntityID = core.ReadMinecraftEntityID(r)
}

func (p *ClientboundMountScreenOpen) Write(w *buf.Writer) {
	w.VarInt(p.ContainerID)
	w.VarU32(p.InventoryColumns)
	core.WriteMinecraftEntityID(w, p.EntityID)
}
