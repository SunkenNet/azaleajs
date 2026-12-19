package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundUseItemOn struct {
	Hand     InteractionHand
	BlockHit BlockHit
	Seq      uint32
}

func (*ServerboundUseItemOn) ID() int32 { return packetid.PlayServerboundUseItemOn }

func (*ServerboundUseItemOn) serverboundPacket() {}

func (p *ServerboundUseItemOn) Read(r *buf.Reader) {
	p.Hand = ReadInteractionHand(r)
	p.BlockHit = ReadBlockHit(r)
	p.Seq = r.VarU32()
}

func (p *ServerboundUseItemOn) Write(w *buf.Writer) {
	WriteInteractionHand(w, p.Hand)
	WriteBlockHit(w, p.BlockHit)
	w.VarU32(p.Seq)
}

type BlockHit struct {
	BlockPos    core.BlockPos
	Direction   core.Direction
	Location    core.Vec3
	Inside      bool
	WorldBorder bool
}

// ReadBlockHit reads the hit position as an f32 offset from the block, and
// stores it absolute.
func ReadBlockHit(r *buf.Reader) BlockHit {
	h := BlockHit{BlockPos: core.ReadBlockPos(r), Direction: core.ReadDirection(r)}
	cursor := core.ReadVec3f32(r)
	h.Location = h.BlockPos.Vec3().Add(cursor.Vec3())
	h.Inside = r.Bool()
	h.WorldBorder = r.Bool()
	return h
}

func WriteBlockHit(w *buf.Writer, h BlockHit) {
	core.WriteBlockPos(w, h.BlockPos)
	core.WriteDirection(w, h.Direction)
	core.WriteVec3f32(w, h.Location.Sub(h.BlockPos.Vec3()).Vec3f32())
	w.Bool(h.Inside)
	w.Bool(h.WorldBorder)
}
