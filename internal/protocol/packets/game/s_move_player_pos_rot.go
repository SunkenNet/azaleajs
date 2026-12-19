package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundMovePlayerPosRot struct {
	Pos           core.Vec3
	LookDirection core.LookDirection
	Flags         core.MoveFlags
}

func (*ServerboundMovePlayerPosRot) ID() int32 { return packetid.PlayServerboundMovePlayerPosRot }

func (*ServerboundMovePlayerPosRot) serverboundPacket() {}

func (p *ServerboundMovePlayerPosRot) Read(r *buf.Reader) {
	p.Pos = core.ReadVec3(r)
	p.LookDirection = core.ReadLookDirection(r)
	p.Flags = core.ReadMoveFlags(r)
}

func (p *ServerboundMovePlayerPosRot) Write(w *buf.Writer) {
	core.WriteVec3(w, p.Pos)
	core.WriteLookDirection(w, p.LookDirection)
	core.WriteMoveFlags(w, p.Flags)
}
