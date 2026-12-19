package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundSetJigsawBlock struct {
	Pos               core.BlockPos
	Name              core.Identifier
	Target            core.Identifier
	Pool              core.Identifier
	FinalState        string
	Joint             string
	SelectionPriority int32
	PlacementPriority int32
}

func (*ServerboundSetJigsawBlock) ID() int32 { return packetid.PlayServerboundSetJigsawBlock }

func (*ServerboundSetJigsawBlock) serverboundPacket() {}

func (p *ServerboundSetJigsawBlock) Read(r *buf.Reader) {
	p.Pos = core.ReadBlockPos(r)
	p.Name = core.ReadIdentifier(r)
	p.Target = core.ReadIdentifier(r)
	p.Pool = core.ReadIdentifier(r)
	p.FinalState = r.Text()
	p.Joint = r.Text()
	p.SelectionPriority = r.VarInt()
	p.PlacementPriority = r.VarInt()
}

func (p *ServerboundSetJigsawBlock) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Pos)
	core.WriteIdentifier(w, p.Name)
	core.WriteIdentifier(w, p.Target)
	core.WriteIdentifier(w, p.Pool)
	w.Text(p.FinalState)
	w.Text(p.Joint)
	w.VarInt(p.SelectionPriority)
	w.VarInt(p.PlacementPriority)
}
