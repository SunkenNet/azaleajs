package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetHeldSlot struct {
	Slot uint32
}

func (*ClientboundSetHeldSlot) ID() int32 { return packetid.PlayClientboundSetHeldSlot }

func (*ClientboundSetHeldSlot) clientboundPacket() {}

func (p *ClientboundSetHeldSlot) Read(r *buf.Reader) {
	p.Slot = r.VarU32()
}

func (p *ClientboundSetHeldSlot) Write(w *buf.Writer) {
	w.VarU32(p.Slot)
}
