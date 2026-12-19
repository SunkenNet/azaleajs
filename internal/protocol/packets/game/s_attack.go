package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundAttack struct {
	EntityID core.MinecraftEntityID
}

func (*ServerboundAttack) ID() int32 { return packetid.PlayServerboundAttack }

func (*ServerboundAttack) serverboundPacket() {}

func (p *ServerboundAttack) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
}

func (p *ServerboundAttack) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
}
