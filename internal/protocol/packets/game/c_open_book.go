package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundOpenBook struct {
	Hand InteractionHand
}

func (*ClientboundOpenBook) ID() int32 { return packetid.PlayClientboundOpenBook }

func (*ClientboundOpenBook) clientboundPacket() {}

func (p *ClientboundOpenBook) Read(r *buf.Reader) {
	p.Hand = ReadInteractionHand(r)
}

func (p *ClientboundOpenBook) Write(w *buf.Writer) {
	WriteInteractionHand(w, p.Hand)
}
