package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundTeleportEntity struct {
	EntityID core.MinecraftEntityID
	Change   core.PositionMoveRotation
	Relative core.RelativeMovements
	OnGround bool
}

func (*ClientboundTeleportEntity) ID() int32 { return packetid.PlayClientboundTeleportEntity }

func (*ClientboundTeleportEntity) clientboundPacket() {}

func (p *ClientboundTeleportEntity) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Change = core.ReadPositionMoveRotation(r)
	p.Relative = core.ReadRelativeMovements(r)
	p.OnGround = r.Bool()
}

func (p *ClientboundTeleportEntity) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	core.WritePositionMoveRotation(w, p.Change)
	core.WriteRelativeMovements(w, p.Relative)
	w.Bool(p.OnGround)
}
