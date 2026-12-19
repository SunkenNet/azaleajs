package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundChangeDifficulty struct {
	Difficulty core.Difficulty
	Locked     bool
}

func (*ClientboundChangeDifficulty) ID() int32 { return packetid.PlayClientboundChangeDifficulty }

func (*ClientboundChangeDifficulty) clientboundPacket() {}

func (p *ClientboundChangeDifficulty) Read(r *buf.Reader) {
	p.Difficulty = core.ReadDifficulty(r)
	p.Locked = r.Bool()
}

func (p *ClientboundChangeDifficulty) Write(w *buf.Writer) {
	core.WriteDifficulty(w, p.Difficulty)
	w.Bool(p.Locked)
}
