package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundAcceptTeleportation struct {
	TeleportID uint32
	Position   core.Vec3
	Direction  core.LookDirection
}

func (*ServerboundAcceptTeleportation) ID() int32 { return packetid.PlayServerboundAcceptTeleportation }

func (*ServerboundAcceptTeleportation) serverboundPacket() {}

func (p *ServerboundAcceptTeleportation) Read(r *buf.Reader) {
	p.TeleportID = r.VarU32()
	p.Position = core.ReadVec3(r)
	p.Direction = core.ReadLookDirection(r)
}

func (p *ServerboundAcceptTeleportation) Write(w *buf.Writer) {
	w.VarU32(p.TeleportID)
	core.WriteVec3(w, p.Position)
	core.WriteLookDirection(w, p.Direction)
}
