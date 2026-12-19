package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundPickItemFromEntity struct {
	EntityID    core.MinecraftEntityID
	IncludeData bool
}

func (*ServerboundPickItemFromEntity) ID() int32 { return packetid.PlayServerboundPickItemFromEntity }

func (*ServerboundPickItemFromEntity) serverboundPacket() {}

func (p *ServerboundPickItemFromEntity) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.IncludeData = r.Bool()
}

func (p *ServerboundPickItemFromEntity) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	w.Bool(p.IncludeData)
}
