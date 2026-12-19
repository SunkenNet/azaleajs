package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundContainerButtonClick struct {
	ContainerID int32
	ButtonID    uint32
}

func (*ServerboundContainerButtonClick) ID() int32 {
	return packetid.PlayServerboundContainerButtonClick
}

func (*ServerboundContainerButtonClick) serverboundPacket() {}

func (p *ServerboundContainerButtonClick) Read(r *buf.Reader) {
	p.ContainerID = r.VarInt()
	p.ButtonID = r.VarU32()
}

func (p *ServerboundContainerButtonClick) Write(w *buf.Writer) {
	w.VarInt(p.ContainerID)
	w.VarU32(p.ButtonID)
}
