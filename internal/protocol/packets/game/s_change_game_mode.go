package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundChangeGameMode struct {
	Mode core.GameMode
}

func (*ServerboundChangeGameMode) ID() int32 { return packetid.PlayServerboundChangeGameMode }

func (*ServerboundChangeGameMode) serverboundPacket() {}

func (p *ServerboundChangeGameMode) Read(r *buf.Reader) {
	p.Mode = core.ReadGameMode(r)
}

func (p *ServerboundChangeGameMode) Write(w *buf.Writer) {
	core.WriteGameMode(w, p.Mode)
}
