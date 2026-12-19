package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundUpdateMobEffect struct {
	EntityID  core.MinecraftEntityID
	MobEffect registry.MobEffect
	Data      entity.MobEffectData
}

func (*ClientboundUpdateMobEffect) ID() int32 { return packetid.PlayClientboundUpdateMobEffect }

func (*ClientboundUpdateMobEffect) clientboundPacket() {}

func (p *ClientboundUpdateMobEffect) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.MobEffect = registry.Read[registry.MobEffect](r)
	p.Data = entity.ReadMobEffectData(r)
}

func (p *ClientboundUpdateMobEffect) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	registry.Write[registry.MobEffect](w, p.MobEffect)
	entity.WriteMobEffectData(w, p.Data)
}
