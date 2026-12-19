package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

// ServerboundSignUpdate follows vanilla 26.3: the lines, then the side as a
// SignTextSlot id (0 back, 1 front), where azalea has the side first.
type ServerboundSignUpdate struct {
	Pos         core.BlockPos
	IsFrontText bool
	Lines       [4]string
}

func (*ServerboundSignUpdate) ID() int32 { return packetid.PlayServerboundSignUpdate }

func (*ServerboundSignUpdate) serverboundPacket() {}

func (p *ServerboundSignUpdate) Read(r *buf.Reader) {
	p.Pos = core.ReadBlockPos(r)
	for i := range p.Lines {
		p.Lines[i] = r.Text()
	}
	p.IsFrontText = r.VarInt() == 1
}

func (p *ServerboundSignUpdate) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Pos)
	for _, v := range p.Lines {
		w.Text(v)
	}
	if p.IsFrontText {
		w.VarInt(1)
	} else {
		w.VarInt(0)
	}
}
