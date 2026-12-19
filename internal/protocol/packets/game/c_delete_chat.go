package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundDeleteChat struct {
	Signature PackedMessageSignature
}

func (*ClientboundDeleteChat) ID() int32 { return packetid.PlayClientboundDeleteChat }

func (*ClientboundDeleteChat) clientboundPacket() {}

func (p *ClientboundDeleteChat) Read(r *buf.Reader) {
	p.Signature = ReadPackedMessageSignature(r)
}

func (p *ClientboundDeleteChat) Write(w *buf.Writer) {
	WritePackedMessageSignature(w, p.Signature)
}
