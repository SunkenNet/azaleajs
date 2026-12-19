package game

import (
	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundAddTransientBlock struct {
	Pos        core.BlockPos
	BlockState block.State
}

func (*ClientboundAddTransientBlock) ID() int32 { return packetid.PlayClientboundAddTransientBlock }

func (*ClientboundAddTransientBlock) clientboundPacket() {}

func (p *ClientboundAddTransientBlock) Read(r *buf.Reader) {
	p.Pos = core.ReadBlockPos(r)
	p.BlockState = common.ReadBlockState(r)
}

func (p *ClientboundAddTransientBlock) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Pos)
	common.WriteBlockState(w, p.BlockState)
}
