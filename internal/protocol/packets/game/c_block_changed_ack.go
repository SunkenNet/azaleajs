package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundBlockChangedAck struct {
	Seq uint32
}

func (*ClientboundBlockChangedAck) ID() int32 { return packetid.PlayClientboundBlockChangedAck }

func (*ClientboundBlockChangedAck) clientboundPacket() {}

func (p *ClientboundBlockChangedAck) Read(r *buf.Reader) {
	p.Seq = r.VarU32()
}

func (p *ClientboundBlockChangedAck) Write(w *buf.Writer) {
	w.VarU32(p.Seq)
}
