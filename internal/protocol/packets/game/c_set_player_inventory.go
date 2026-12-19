package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetPlayerInventory struct {
	Slot     uint32
	Contents item.ItemStack
}

func (*ClientboundSetPlayerInventory) ID() int32 { return packetid.PlayClientboundSetPlayerInventory }

func (*ClientboundSetPlayerInventory) clientboundPacket() {}

func (p *ClientboundSetPlayerInventory) Read(r *buf.Reader) {
	p.Slot = r.VarU32()
	p.Contents = item.ReadItemStack(r)
}

func (p *ClientboundSetPlayerInventory) Write(w *buf.Writer) {
	w.VarU32(p.Slot)
	item.WriteItemStack(w, p.Contents)
}
