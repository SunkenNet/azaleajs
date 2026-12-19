package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundBlockEntityTagQuery struct {
	TransactionID uint32
	Pos           core.BlockPos
}

func (*ServerboundBlockEntityTagQuery) ID() int32 { return packetid.PlayServerboundBlockEntityTagQuery }

func (*ServerboundBlockEntityTagQuery) serverboundPacket() {}

func (p *ServerboundBlockEntityTagQuery) Read(r *buf.Reader) {
	p.TransactionID = r.VarU32()
	p.Pos = core.ReadBlockPos(r)
}

func (p *ServerboundBlockEntityTagQuery) Write(w *buf.Writer) {
	w.VarU32(p.TransactionID)
	core.WriteBlockPos(w, p.Pos)
}
