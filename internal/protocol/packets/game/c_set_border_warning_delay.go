package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetBorderWarningDelay struct {
	WarningDelay uint32
}

func (*ClientboundSetBorderWarningDelay) ID() int32 {
	return packetid.PlayClientboundSetBorderWarningDelay
}

func (*ClientboundSetBorderWarningDelay) clientboundPacket() {}

func (p *ClientboundSetBorderWarningDelay) Read(r *buf.Reader) {
	p.WarningDelay = r.VarU32()
}

func (p *ClientboundSetBorderWarningDelay) Write(w *buf.Writer) {
	w.VarU32(p.WarningDelay)
}
