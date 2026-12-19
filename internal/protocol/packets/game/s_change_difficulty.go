package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundChangeDifficulty struct {
	Difficulty core.Difficulty
}

func (*ServerboundChangeDifficulty) ID() int32 { return packetid.PlayServerboundChangeDifficulty }

func (*ServerboundChangeDifficulty) serverboundPacket() {}

func (p *ServerboundChangeDifficulty) Read(r *buf.Reader) {
	p.Difficulty = core.ReadDifficulty(r)
}

func (p *ServerboundChangeDifficulty) Write(w *buf.Writer) {
	core.WriteDifficulty(w, p.Difficulty)
}
