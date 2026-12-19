package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundUseItem struct {
	Hand InteractionHand
	Seq  uint32
	YRot float32
	XRot float32
}

func (*ServerboundUseItem) ID() int32 { return packetid.PlayServerboundUseItem }

func (*ServerboundUseItem) serverboundPacket() {}

func (p *ServerboundUseItem) Read(r *buf.Reader) {
	p.Hand = ReadInteractionHand(r)
	p.Seq = r.VarU32()
	p.YRot = r.F32()
	p.XRot = r.F32()
}

func (p *ServerboundUseItem) Write(w *buf.Writer) {
	WriteInteractionHand(w, p.Hand)
	w.VarU32(p.Seq)
	w.F32(p.YRot)
	w.F32(p.XRot)
}
