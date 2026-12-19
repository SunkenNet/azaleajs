package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

// ServerboundPickItemFromBlock is vanilla 26.3's block and include-data
// flag; azalea still sends a slot.
type ServerboundPickItemFromBlock struct {
	Pos         core.BlockPos
	IncludeData bool
}

func (*ServerboundPickItemFromBlock) ID() int32 { return packetid.PlayServerboundPickItemFromBlock }

func (*ServerboundPickItemFromBlock) serverboundPacket() {}

func (p *ServerboundPickItemFromBlock) Read(r *buf.Reader) {
	p.Pos = core.ReadBlockPos(r)
	p.IncludeData = r.Bool()
}

func (p *ServerboundPickItemFromBlock) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Pos)
	w.Bool(p.IncludeData)
}
