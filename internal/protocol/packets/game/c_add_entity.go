package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundAddEntity struct {
	EntityID   core.MinecraftEntityID
	UUID       core.UUID
	EntityType registry.EntityKind
	Position   core.Vec3
	Movement   core.LpVec3
	XRot       int8
	YRot       int8
	YHeadRot   int8
	Data       int32
}

func (*ClientboundAddEntity) ID() int32 { return packetid.PlayClientboundAddEntity }

func (*ClientboundAddEntity) clientboundPacket() {}

func (p *ClientboundAddEntity) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.UUID = core.ReadUUID(r)
	p.EntityType = registry.Read[registry.EntityKind](r)
	p.Position = core.ReadVec3(r)
	p.Movement = core.ReadLpVec3(r)
	p.XRot = r.I8()
	p.YRot = r.I8()
	p.YHeadRot = r.I8()
	p.Data = r.VarInt()
}

func (p *ClientboundAddEntity) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	core.WriteUUID(w, p.UUID)
	registry.Write[registry.EntityKind](w, p.EntityType)
	core.WriteVec3(w, p.Position)
	core.WriteLpVec3(w, p.Movement)
	w.I8(p.XRot)
	w.I8(p.YRot)
	w.I8(p.YHeadRot)
	w.VarInt(p.Data)
}
