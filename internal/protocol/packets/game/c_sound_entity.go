package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundSoundEntity struct {
	Sound    registry.Holder[registry.SoundEvent, core.CustomSound]
	Source   core.SoundSource
	EntityID core.MinecraftEntityID
	Volume   float32
	Pitch    float32
	Seed     uint64
}

func (*ClientboundSoundEntity) ID() int32 { return packetid.PlayClientboundSoundEntity }

func (*ClientboundSoundEntity) clientboundPacket() {}

func (p *ClientboundSoundEntity) Read(r *buf.Reader) {
	p.Sound = registry.ReadHolder[registry.SoundEvent](r, core.ReadCustomSound)
	p.Source = core.ReadSoundSource(r)
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Volume = r.F32()
	p.Pitch = r.F32()
	p.Seed = r.U64()
}

func (p *ClientboundSoundEntity) Write(w *buf.Writer) {
	registry.WriteHolder(w, p.Sound, core.WriteCustomSound)
	core.WriteSoundSource(w, p.Source)
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	w.F32(p.Volume)
	w.F32(p.Pitch)
	w.U64(p.Seed)
}
