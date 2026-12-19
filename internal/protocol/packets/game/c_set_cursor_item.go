package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetCursorItem struct {
	Contents item.ItemStack
}

func (*ClientboundSetCursorItem) ID() int32 { return packetid.PlayClientboundSetCursorItem }

func (*ClientboundSetCursorItem) clientboundPacket() {}

func (p *ClientboundSetCursorItem) Read(r *buf.Reader) {
	p.Contents = item.ReadItemStack(r)
}

func (p *ClientboundSetCursorItem) Write(w *buf.Writer) {
	item.WriteItemStack(w, p.Contents)
}
