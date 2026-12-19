package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetBorderLerpSize struct {
	OldSize  float64
	NewSize  float64
	LerpTime uint64
}

func (*ClientboundSetBorderLerpSize) ID() int32 { return packetid.PlayClientboundSetBorderLerpSize }

func (*ClientboundSetBorderLerpSize) clientboundPacket() {}

func (p *ClientboundSetBorderLerpSize) Read(r *buf.Reader) {
	p.OldSize = r.F64()
	p.NewSize = r.F64()
	p.LerpTime = r.VarU64()
}

func (p *ClientboundSetBorderLerpSize) Write(w *buf.Writer) {
	w.F64(p.OldSize)
	w.F64(p.NewSize)
	w.VarU64(p.LerpTime)
}
