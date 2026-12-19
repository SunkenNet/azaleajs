package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundTeleportToEntity struct {
	UUID core.UUID
}

func (*ServerboundTeleportToEntity) ID() int32 { return packetid.PlayServerboundTeleportToEntity }

func (*ServerboundTeleportToEntity) serverboundPacket() {}

func (p *ServerboundTeleportToEntity) Read(r *buf.Reader) {
	p.UUID = core.ReadUUID(r)
}

func (p *ServerboundTeleportToEntity) Write(w *buf.Writer) {
	core.WriteUUID(w, p.UUID)
}
