package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundMoveMinecartAlongTrack struct {
	EntityID  core.MinecraftEntityID
	LerpSteps []MinecartStep
}

func (*ClientboundMoveMinecartAlongTrack) ID() int32 {
	return packetid.PlayClientboundMoveMinecartAlongTrack
}

func (*ClientboundMoveMinecartAlongTrack) clientboundPacket() {}

func (p *ClientboundMoveMinecartAlongTrack) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.LerpSteps = buf.List(r, ReadMinecartStep)
}

func (p *ClientboundMoveMinecartAlongTrack) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	buf.WriteList(w, p.LerpSteps, WriteMinecartStep)
}

type MinecartStep struct {
	Position core.Vec3
	Movement core.Vec3
	YRot     uint8
	XRot     uint8
	Weight   float32
}

func ReadMinecartStep(r *buf.Reader) MinecartStep {
	return MinecartStep{
		Position: core.ReadVec3(r),
		Movement: core.ReadVec3(r),
		YRot:     r.U8(),
		XRot:     r.U8(),
		Weight:   r.F32(),
	}
}

func WriteMinecartStep(w *buf.Writer, v MinecartStep) {
	core.WriteVec3(w, v.Position)
	core.WriteVec3(w, v.Movement)
	w.U8(v.YRot)
	w.U8(v.XRot)
	w.F32(v.Weight)
}
