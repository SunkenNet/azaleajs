package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundContainerClose struct {
	ContainerID int32
}

func (*ClientboundContainerClose) ID() int32 { return packetid.PlayClientboundContainerClose }

func (*ClientboundContainerClose) clientboundPacket() {}

func (p *ClientboundContainerClose) Read(r *buf.Reader) {
	p.ContainerID = r.VarInt()
}

func (p *ClientboundContainerClose) Write(w *buf.Writer) {
	w.VarInt(p.ContainerID)
}
