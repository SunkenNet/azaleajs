package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetHealth struct {
	Health     float32
	Food       uint32
	Saturation float32
}

func (*ClientboundSetHealth) ID() int32 { return packetid.PlayClientboundSetHealth }

func (*ClientboundSetHealth) clientboundPacket() {}

func (p *ClientboundSetHealth) Read(r *buf.Reader) {
	p.Health = r.F32()
	p.Food = r.VarU32()
	p.Saturation = r.F32()
}

func (p *ClientboundSetHealth) Write(w *buf.Writer) {
	w.F32(p.Health)
	w.VarU32(p.Food)
	w.F32(p.Saturation)
}
