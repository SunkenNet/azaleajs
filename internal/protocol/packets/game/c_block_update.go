package game

import (
	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundBlockUpdate struct {
	Pos        core.BlockPos
	BlockState block.State
}

func (*ClientboundBlockUpdate) ID() int32 { return packetid.PlayClientboundBlockUpdate }

func (*ClientboundBlockUpdate) clientboundPacket() {}

func (p *ClientboundBlockUpdate) Read(r *buf.Reader) {
	p.Pos = core.ReadBlockPos(r)
	p.BlockState = common.ReadBlockState(r)
}

func (p *ClientboundBlockUpdate) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Pos)
	common.WriteBlockState(w, p.BlockState)
}
