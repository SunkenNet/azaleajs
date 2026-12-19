package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundContainerSlotStateChanged struct {
	SlotID      uint32
	ContainerID int32
	NewState    bool
}

func (*ServerboundContainerSlotStateChanged) ID() int32 {
	return packetid.PlayServerboundContainerSlotStateChanged
}

func (*ServerboundContainerSlotStateChanged) serverboundPacket() {}

func (p *ServerboundContainerSlotStateChanged) Read(r *buf.Reader) {
	p.SlotID = r.VarU32()
	p.ContainerID = r.VarInt()
	p.NewState = r.Bool()
}

func (p *ServerboundContainerSlotStateChanged) Write(w *buf.Writer) {
	w.VarU32(p.SlotID)
	w.VarInt(p.ContainerID)
	w.Bool(p.NewState)
}
