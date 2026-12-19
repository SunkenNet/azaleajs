package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundMovePlayerRot struct {
	LookDirection core.LookDirection
	Flags         core.MoveFlags
}

func (*ServerboundMovePlayerRot) ID() int32 { return packetid.PlayServerboundMovePlayerRot }

func (*ServerboundMovePlayerRot) serverboundPacket() {}

func (p *ServerboundMovePlayerRot) Read(r *buf.Reader) {
	p.LookDirection = core.ReadLookDirection(r)
	p.Flags = core.ReadMoveFlags(r)
}

func (p *ServerboundMovePlayerRot) Write(w *buf.Writer) {
	core.WriteLookDirection(w, p.LookDirection)
	core.WriteMoveFlags(w, p.Flags)
}
