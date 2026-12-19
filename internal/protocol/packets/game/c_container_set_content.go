package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundContainerSetContent struct {
	ContainerID int32
	StateID     uint32
	Items       []item.ItemStack
	CarriedItem item.ItemStack
}

func (*ClientboundContainerSetContent) ID() int32 { return packetid.PlayClientboundContainerSetContent }

func (*ClientboundContainerSetContent) clientboundPacket() {}

func (p *ClientboundContainerSetContent) Read(r *buf.Reader) {
	p.ContainerID = r.VarInt()
	p.StateID = r.VarU32()
	p.Items = buf.List(r, item.ReadItemStack)
	p.CarriedItem = item.ReadItemStack(r)
}

func (p *ClientboundContainerSetContent) Write(w *buf.Writer) {
	w.VarInt(p.ContainerID)
	w.VarU32(p.StateID)
	buf.WriteList(w, p.Items, item.WriteItemStack)
	item.WriteItemStack(w, p.CarriedItem)
}
