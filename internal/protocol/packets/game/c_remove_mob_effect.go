package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundRemoveMobEffect struct {
	EntityID core.MinecraftEntityID
	Effect   registry.MobEffect
}

func (*ClientboundRemoveMobEffect) ID() int32 { return packetid.PlayClientboundRemoveMobEffect }

func (*ClientboundRemoveMobEffect) clientboundPacket() {}

func (p *ClientboundRemoveMobEffect) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Effect = registry.Read[registry.MobEffect](r)
}

func (p *ClientboundRemoveMobEffect) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	registry.Write[registry.MobEffect](w, p.Effect)
}
