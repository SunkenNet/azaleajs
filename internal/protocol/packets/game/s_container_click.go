package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/inventory"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundContainerClick struct {
	ContainerID  int32
	StateID      uint32
	SlotNum      int16
	ButtonNum    uint8
	ClickType    inventory.ClickType
	ChangedSlots []buf.Pair[uint16, item.HashedStack]
	CarriedItem  item.HashedStack
}

func (*ServerboundContainerClick) ID() int32 { return packetid.PlayServerboundContainerClick }

func (*ServerboundContainerClick) serverboundPacket() {}

func (p *ServerboundContainerClick) Read(r *buf.Reader) {
	p.ContainerID = r.VarInt()
	p.StateID = r.VarU32()
	p.SlotNum = r.I16()
	p.ButtonNum = r.U8()
	p.ClickType = inventory.ReadClickType(r)
	p.ChangedSlots = buf.Map(r, (*buf.Reader).U16, item.ReadHashedStack)
	p.CarriedItem = item.ReadHashedStack(r)
}

func (p *ServerboundContainerClick) Write(w *buf.Writer) {
	w.VarInt(p.ContainerID)
	w.VarU32(p.StateID)
	w.I16(p.SlotNum)
	w.U8(p.ButtonNum)
	inventory.WriteClickType(w, p.ClickType)
	buf.WriteMap(w, p.ChangedSlots, (*buf.Writer).U16, item.WriteHashedStack)
	item.WriteHashedStack(w, p.CarriedItem)
}
