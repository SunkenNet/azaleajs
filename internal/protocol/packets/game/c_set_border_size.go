package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetBorderSize struct {
	Size float64
}

func (*ClientboundSetBorderSize) ID() int32 { return packetid.PlayClientboundSetBorderSize }

func (*ClientboundSetBorderSize) clientboundPacket() {}

func (p *ClientboundSetBorderSize) Read(r *buf.Reader) {
	p.Size = r.F64()
}

func (p *ClientboundSetBorderSize) Write(w *buf.Writer) {
	w.F64(p.Size)
}
