package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundJigsawGenerate struct {
	Pos         core.BlockPos
	Levels      uint32
	KeepJigsaws bool
}

func (*ServerboundJigsawGenerate) ID() int32 { return packetid.PlayServerboundJigsawGenerate }

func (*ServerboundJigsawGenerate) serverboundPacket() {}

func (p *ServerboundJigsawGenerate) Read(r *buf.Reader) {
	p.Pos = core.ReadBlockPos(r)
	p.Levels = r.VarU32()
	p.KeepJigsaws = r.Bool()
}

func (p *ServerboundJigsawGenerate) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Pos)
	w.VarU32(p.Levels)
	w.Bool(p.KeepJigsaws)
}
