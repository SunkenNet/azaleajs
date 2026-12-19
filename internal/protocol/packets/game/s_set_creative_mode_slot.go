package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundSetCreativeModeSlot struct {
	SlotNum   uint16
	ItemStack item.ItemStack
}

func (*ServerboundSetCreativeModeSlot) ID() int32 { return packetid.PlayServerboundSetCreativeModeSlot }

func (*ServerboundSetCreativeModeSlot) serverboundPacket() {}

func (p *ServerboundSetCreativeModeSlot) Read(r *buf.Reader) {
	p.SlotNum = r.U16()
	p.ItemStack = item.ReadUntrustedItemStack(r)
}

func (p *ServerboundSetCreativeModeSlot) Write(w *buf.Writer) {
	w.U16(p.SlotNum)
	item.WriteUntrustedItemStack(w, p.ItemStack)
}
