package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundEntityPositionSync struct {
	EntityID      core.MinecraftEntityID
	Position      PositionPath
	LookDirection core.LookDirection
	HeadYaw       float32
	OnGround      bool
}

func (*ClientboundEntityPositionSync) ID() int32 { return packetid.PlayClientboundEntityPositionSync }

func (*ClientboundEntityPositionSync) clientboundPacket() {}

func (p *ClientboundEntityPositionSync) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Position = ReadPositionPath(r)
	p.LookDirection = core.ReadLookDirection(r)
	p.HeadYaw = r.F32()
	p.OnGround = r.Bool()
}

func (p *ClientboundEntityPositionSync) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	WritePositionPath(w, p.Position)
	core.WriteLookDirection(w, p.LookDirection)
	w.F32(p.HeadYaw)
	w.Bool(p.OnGround)
}

type PositionPath interface{ isPositionPath() }

type PositionPathLinear struct {
	Value core.Vec3
}

type PositionPathStepped struct {
	Value            []PositionStep
	StartImmediately bool
}

func (PositionPathLinear) isPositionPath()  {}
func (PositionPathStepped) isPositionPath() {}

func ReadPositionPath(r *buf.Reader) PositionPath {
	switch r.VarU32() {
	case 1:
		return PositionPathStepped{Value: buf.List(r, ReadPositionStep), StartImmediately: r.Bool()}
	}
	return PositionPathLinear{Value: core.ReadVec3(r)}
}

func WritePositionPath(w *buf.Writer, v PositionPath) {
	switch v := v.(type) {
	case PositionPathLinear:
		w.VarU32(0)
		core.WriteVec3(w, v.Value)
	case PositionPathStepped:
		w.VarU32(1)
		buf.WriteList(w, v.Value, WritePositionStep)
		w.Bool(v.StartImmediately)
	default:
		w.Failf("unknown PositionPath variant %T", v)
	}
}

type PositionStep struct {
	Pos        core.Vec3
	TickOffset int32
}

func ReadPositionStep(r *buf.Reader) PositionStep {
	return PositionStep{
		Pos:        core.ReadVec3(r),
		TickOffset: r.VarInt(),
	}
}

func WritePositionStep(w *buf.Writer, v PositionStep) {
	core.WriteVec3(w, v.Pos)
	w.VarInt(v.TickOffset)
}
