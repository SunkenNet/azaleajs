package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundTickingStep struct {
	TickSteps uint32
}

func (*ClientboundTickingStep) ID() int32 { return packetid.PlayClientboundTickingStep }

func (*ClientboundTickingStep) clientboundPacket() {}

func (p *ClientboundTickingStep) Read(r *buf.Reader) {
	p.TickSteps = r.VarU32()
}

func (p *ClientboundTickingStep) Write(w *buf.Writer) {
	w.VarU32(p.TickSteps)
}
