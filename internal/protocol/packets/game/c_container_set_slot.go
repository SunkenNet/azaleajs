package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundContainerSetSlot struct {
	ContainerID int32
	StateID     uint32
	Slot        uint16
	ItemStack   item.ItemStack
}

func (*ClientboundContainerSetSlot) ID() int32 { return packetid.PlayClientboundContainerSetSlot }

func (*ClientboundContainerSetSlot) clientboundPacket() {}

func (p *ClientboundContainerSetSlot) Read(r *buf.Reader) {
	p.ContainerID = r.VarInt()
	p.StateID = r.VarU32()
	p.Slot = r.U16()
	p.ItemStack = item.ReadItemStack(r)
}

func (p *ClientboundContainerSetSlot) Write(w *buf.Writer) {
	w.VarInt(p.ContainerID)
	w.VarU32(p.StateID)
	w.U16(p.Slot)
	item.WriteItemStack(w, p.ItemStack)
}
