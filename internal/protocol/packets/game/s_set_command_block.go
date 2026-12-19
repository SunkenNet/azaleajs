package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundSetCommandBlock struct {
	Pos         core.BlockPos
	Command     string
	Mode        Mode
	TrackOutput bool
	Conditional bool
	Automatic   bool
}

func (*ServerboundSetCommandBlock) ID() int32 { return packetid.PlayServerboundSetCommandBlock }

func (*ServerboundSetCommandBlock) serverboundPacket() {}

type Mode int32

const (
	ModeSequence Mode = iota
	ModeAuto
	ModeRedstone
)

func (p *ServerboundSetCommandBlock) Read(r *buf.Reader) {
	p.Pos = core.ReadBlockPos(r)
	p.Command = r.Text()
	p.Mode = common.ReadEnum[Mode](r, 3)
	set := core.ReadFixedBitSet(r, 3)
	p.TrackOutput = set.Index(0)
	p.Conditional = set.Index(1)
	p.Automatic = set.Index(2)
}

func (p *ServerboundSetCommandBlock) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Pos)
	w.Text(p.Command)
	w.VarU32(uint32(p.Mode))
	common.WriteFlags(w, p.TrackOutput, p.Conditional, p.Automatic)
}
