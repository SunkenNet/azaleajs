package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

// ClientboundAddEntityMotion is a push added to an entity's velocity, such as an explosion's knockback.
type ClientboundAddEntityMotion struct {
	EntityID core.MinecraftEntityID
	Impulse  core.LpVec3
}

func (*ClientboundAddEntityMotion) ID() int32 { return packetid.PlayClientboundAddEntityMotion }

func (*ClientboundAddEntityMotion) clientboundPacket() {}

func (p *ClientboundAddEntityMotion) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Impulse = core.ReadLpVec3(r)
}

func (p *ClientboundAddEntityMotion) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	core.WriteLpVec3(w, p.Impulse)
}
