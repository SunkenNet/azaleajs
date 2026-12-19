package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundMoveVehicle struct {
	Pos           core.Vec3
	LookDirection core.LookDirection
}

func (*ClientboundMoveVehicle) ID() int32 { return packetid.PlayClientboundMoveVehicle }

func (*ClientboundMoveVehicle) clientboundPacket() {}

func (p *ClientboundMoveVehicle) Read(r *buf.Reader) {
	p.Pos = core.ReadVec3(r)
	p.LookDirection = core.ReadLookDirection(r)
}

func (p *ClientboundMoveVehicle) Write(w *buf.Writer) {
	core.WriteVec3(w, p.Pos)
	core.WriteLookDirection(w, p.LookDirection)
}
