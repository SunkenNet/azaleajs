package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundSetTestBlock struct {
	Position core.BlockPos
	Mode     TestBlockMode
	Message  string
}

func (*ServerboundSetTestBlock) ID() int32 { return packetid.PlayServerboundSetTestBlock }

func (*ServerboundSetTestBlock) serverboundPacket() {}

func (p *ServerboundSetTestBlock) Read(r *buf.Reader) {
	p.Position = core.ReadBlockPos(r)
	p.Mode = common.ReadEnum[TestBlockMode](r, 4)
	p.Message = r.Text()
}

func (p *ServerboundSetTestBlock) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Position)
	w.VarU32(uint32(p.Mode))
	w.Text(p.Message)
}

type TestBlockMode int32

const (
	TestBlockModeStart TestBlockMode = iota
	TestBlockModeLog
	TestBlockModeFail
	TestBlockModeAccept
)
