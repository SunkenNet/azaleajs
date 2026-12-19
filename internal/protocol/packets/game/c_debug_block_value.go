package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundDebugBlockValue struct {
	BlockPos core.BlockPos
	Update   common.DebugSubscriptionUpdate
}

func (*ClientboundDebugBlockValue) ID() int32 { return packetid.PlayClientboundDebugBlockValue }

func (*ClientboundDebugBlockValue) clientboundPacket() {}

func (p *ClientboundDebugBlockValue) Read(r *buf.Reader) {
	p.BlockPos = core.ReadBlockPos(r)
	p.Update = common.ReadDebugSubscriptionUpdate(r)
}

func (p *ClientboundDebugBlockValue) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.BlockPos)
	common.WriteDebugSubscriptionUpdate(w, p.Update)
}
