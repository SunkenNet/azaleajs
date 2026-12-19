package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundLevelEvent struct {
	EventType   uint32
	Pos         core.BlockPos
	Data        uint32
	GlobalEvent bool
}

func (*ClientboundLevelEvent) ID() int32 { return packetid.PlayClientboundLevelEvent }

func (*ClientboundLevelEvent) clientboundPacket() {}

func (p *ClientboundLevelEvent) Read(r *buf.Reader) {
	p.EventType = r.U32()
	p.Pos = core.ReadBlockPos(r)
	p.Data = r.U32()
	p.GlobalEvent = r.Bool()
}

func (p *ClientboundLevelEvent) Write(w *buf.Writer) {
	w.U32(p.EventType)
	core.WriteBlockPos(w, p.Pos)
	w.U32(p.Data)
	w.Bool(p.GlobalEvent)
}
