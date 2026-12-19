package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundContainerClose struct {
	ContainerID int32
}

func (*ServerboundContainerClose) ID() int32 { return packetid.PlayServerboundContainerClose }

func (*ServerboundContainerClose) serverboundPacket() {}

func (p *ServerboundContainerClose) Read(r *buf.Reader) {
	p.ContainerID = r.VarInt()
}

func (p *ServerboundContainerClose) Write(w *buf.Writer) {
	w.VarInt(p.ContainerID)
}
