package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetBorderCenter struct {
	NewCenterX float64
	NewCenterZ float64
}

func (*ClientboundSetBorderCenter) ID() int32 { return packetid.PlayClientboundSetBorderCenter }

func (*ClientboundSetBorderCenter) clientboundPacket() {}

func (p *ClientboundSetBorderCenter) Read(r *buf.Reader) {
	p.NewCenterX = r.F64()
	p.NewCenterZ = r.F64()
}

func (p *ClientboundSetBorderCenter) Write(w *buf.Writer) {
	w.F64(p.NewCenterX)
	w.F64(p.NewCenterZ)
}
