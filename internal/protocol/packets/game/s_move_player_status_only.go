package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundMovePlayerStatusOnly struct {
	Flags core.MoveFlags
}

func (*ServerboundMovePlayerStatusOnly) ID() int32 {
	return packetid.PlayServerboundMovePlayerStatusOnly
}

func (*ServerboundMovePlayerStatusOnly) serverboundPacket() {}

func (p *ServerboundMovePlayerStatusOnly) Read(r *buf.Reader) {
	p.Flags = core.ReadMoveFlags(r)
}

func (p *ServerboundMovePlayerStatusOnly) Write(w *buf.Writer) {
	core.WriteMoveFlags(w, p.Flags)
}
