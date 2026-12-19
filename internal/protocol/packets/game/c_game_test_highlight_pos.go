package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundGameTestHighlightPos struct {
	AbsolutePos core.BlockPos
	RelativePos core.BlockPos
}

func (*ClientboundGameTestHighlightPos) ID() int32 {
	return packetid.PlayClientboundGameTestHighlightPos
}

func (*ClientboundGameTestHighlightPos) clientboundPacket() {}

func (p *ClientboundGameTestHighlightPos) Read(r *buf.Reader) {
	p.AbsolutePos = core.ReadBlockPos(r)
	p.RelativePos = core.ReadBlockPos(r)
}

func (p *ClientboundGameTestHighlightPos) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.AbsolutePos)
	core.WriteBlockPos(w, p.RelativePos)
}
