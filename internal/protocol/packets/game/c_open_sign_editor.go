package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundOpenSignEditor struct {
	Pos         core.BlockPos
	IsFrontText bool
}

func (*ClientboundOpenSignEditor) ID() int32 { return packetid.PlayClientboundOpenSignEditor }

func (*ClientboundOpenSignEditor) clientboundPacket() {}

func (p *ClientboundOpenSignEditor) Read(r *buf.Reader) {
	p.Pos = core.ReadBlockPos(r)
	p.IsFrontText = r.Bool()
}

func (p *ClientboundOpenSignEditor) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Pos)
	w.Bool(p.IsFrontText)
}
