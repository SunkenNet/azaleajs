package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundBlockEvent struct {
	Pos             core.BlockPos
	ActionID        uint8
	ActionParameter uint8
	Block           registry.BlockKind
}

func (*ClientboundBlockEvent) ID() int32 { return packetid.PlayClientboundBlockEvent }

func (*ClientboundBlockEvent) clientboundPacket() {}

func (p *ClientboundBlockEvent) Read(r *buf.Reader) {
	p.Pos = core.ReadBlockPos(r)
	p.ActionID = r.U8()
	p.ActionParameter = r.U8()
	p.Block = registry.Read[registry.BlockKind](r)
}

func (p *ClientboundBlockEvent) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Pos)
	w.U8(p.ActionID)
	w.U8(p.ActionParameter)
	registry.Write[registry.BlockKind](w, p.Block)
}
