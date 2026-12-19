package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundTickingState struct {
	TickRate float32
	IsFrozen bool
}

func (*ClientboundTickingState) ID() int32 { return packetid.PlayClientboundTickingState }

func (*ClientboundTickingState) clientboundPacket() {}

func (p *ClientboundTickingState) Read(r *buf.Reader) {
	p.TickRate = r.F32()
	p.IsFrozen = r.Bool()
}

func (p *ClientboundTickingState) Write(w *buf.Writer) {
	w.F32(p.TickRate)
	w.Bool(p.IsFrozen)
}
