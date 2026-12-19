package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundMovePlayerPos struct {
	Pos   core.Vec3
	Flags core.MoveFlags
}

func (*ServerboundMovePlayerPos) ID() int32 { return packetid.PlayServerboundMovePlayerPos }

func (*ServerboundMovePlayerPos) serverboundPacket() {}

func (p *ServerboundMovePlayerPos) Read(r *buf.Reader) {
	p.Pos = core.ReadVec3(r)
	p.Flags = core.ReadMoveFlags(r)
}

func (p *ServerboundMovePlayerPos) Write(w *buf.Writer) {
	core.WriteVec3(w, p.Pos)
	core.WriteMoveFlags(w, p.Flags)
}
