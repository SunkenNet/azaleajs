package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetTitlesAnimation struct {
	FadeIn  uint32
	Stay    uint32
	FadeOut uint32
}

func (*ClientboundSetTitlesAnimation) ID() int32 { return packetid.PlayClientboundSetTitlesAnimation }

func (*ClientboundSetTitlesAnimation) clientboundPacket() {}

func (p *ClientboundSetTitlesAnimation) Read(r *buf.Reader) {
	p.FadeIn = r.U32()
	p.Stay = r.U32()
	p.FadeOut = r.U32()
}

func (p *ClientboundSetTitlesAnimation) Write(w *buf.Writer) {
	w.U32(p.FadeIn)
	w.U32(p.Stay)
	w.U32(p.FadeOut)
}
