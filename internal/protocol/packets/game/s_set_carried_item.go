package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundSetCarriedItem struct {
	Slot uint16
}

func (*ServerboundSetCarriedItem) ID() int32 { return packetid.PlayServerboundSetCarriedItem }

func (*ServerboundSetCarriedItem) serverboundPacket() {}

func (p *ServerboundSetCarriedItem) Read(r *buf.Reader) {
	p.Slot = r.U16()
}

func (p *ServerboundSetCarriedItem) Write(w *buf.Writer) {
	w.U16(p.Slot)
}
