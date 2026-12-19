package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundMoveEntityRot struct {
	EntityID      core.MinecraftEntityID
	OnGround      bool
	LookDirection core.CompactLookDirection
}

func (*ClientboundMoveEntityRot) ID() int32 { return packetid.PlayClientboundMoveEntityRot }

func (*ClientboundMoveEntityRot) clientboundPacket() {}

func (p *ClientboundMoveEntityRot) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.OnGround = r.Bool()
	p.LookDirection = core.ReadCompactLookDirection(r)
}

func (p *ClientboundMoveEntityRot) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	w.Bool(p.OnGround)
	core.WriteCompactLookDirection(w, p.LookDirection)
}
