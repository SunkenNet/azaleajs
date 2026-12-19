package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundDamageEvent struct {
	EntityID       core.MinecraftEntityID
	SourceTypeID   uint32
	SourceCauseID  core.OptionalEntityID
	SourceDirectID core.OptionalEntityID
	SourcePosition *core.Vec3
}

func (*ClientboundDamageEvent) ID() int32 { return packetid.PlayClientboundDamageEvent }

func (*ClientboundDamageEvent) clientboundPacket() {}

func (p *ClientboundDamageEvent) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.SourceTypeID = r.VarU32()
	p.SourceCauseID = core.ReadOptionalEntityID(r)
	p.SourceDirectID = core.ReadOptionalEntityID(r)
	p.SourcePosition = buf.Option(r, core.ReadVec3)
}

func (p *ClientboundDamageEvent) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	w.VarU32(p.SourceTypeID)
	core.WriteOptionalEntityID(w, p.SourceCauseID)
	core.WriteOptionalEntityID(w, p.SourceDirectID)
	buf.WriteOption(w, p.SourcePosition, core.WriteVec3)
}
