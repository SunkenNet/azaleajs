package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundLockDifficulty struct {
	Locked bool
}

func (*ServerboundLockDifficulty) ID() int32 { return packetid.PlayServerboundLockDifficulty }

func (*ServerboundLockDifficulty) serverboundPacket() {}

func (p *ServerboundLockDifficulty) Read(r *buf.Reader) {
	p.Locked = r.Bool()
}

func (p *ServerboundLockDifficulty) Write(w *buf.Writer) {
	w.Bool(p.Locked)
}
