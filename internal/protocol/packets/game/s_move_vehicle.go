package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundMoveVehicle struct {
	Pos           core.Vec3
	LookDirection core.LookDirection
	OnGround      bool
}

func (*ServerboundMoveVehicle) ID() int32 { return packetid.PlayServerboundMoveVehicle }

func (*ServerboundMoveVehicle) serverboundPacket() {}

func (p *ServerboundMoveVehicle) Read(r *buf.Reader) {
	p.Pos = core.ReadVec3(r)
	p.LookDirection = core.ReadLookDirection(r)
	p.OnGround = r.Bool()
}

func (p *ServerboundMoveVehicle) Write(w *buf.Writer) {
	core.WriteVec3(w, p.Pos)
	core.WriteLookDirection(w, p.LookDirection)
	w.Bool(p.OnGround)
}
