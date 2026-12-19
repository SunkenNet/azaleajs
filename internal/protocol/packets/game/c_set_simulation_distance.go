package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetSimulationDistance struct {
	SimulationDistance uint32
}

func (*ClientboundSetSimulationDistance) ID() int32 {
	return packetid.PlayClientboundSetSimulationDistance
}

func (*ClientboundSetSimulationDistance) clientboundPacket() {}

func (p *ClientboundSetSimulationDistance) Read(r *buf.Reader) {
	p.SimulationDistance = r.VarU32()
}

func (p *ClientboundSetSimulationDistance) Write(w *buf.Writer) {
	w.VarU32(p.SimulationDistance)
}
