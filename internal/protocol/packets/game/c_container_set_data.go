package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundContainerSetData struct {
	ContainerID int32
	Property    uint16
	Value       uint16
}

func (*ClientboundContainerSetData) ID() int32 { return packetid.PlayClientboundContainerSetData }

func (*ClientboundContainerSetData) clientboundPacket() {}

func (p *ClientboundContainerSetData) Read(r *buf.Reader) {
	p.ContainerID = r.VarInt()
	p.Property = r.U16()
	p.Value = r.U16()
}

func (p *ClientboundContainerSetData) Write(w *buf.Writer) {
	w.VarInt(p.ContainerID)
	w.U16(p.Property)
	w.U16(p.Value)
}
