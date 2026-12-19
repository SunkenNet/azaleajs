package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundSound struct {
	Sound  registry.Holder[registry.SoundEvent, core.CustomSound]
	Source core.SoundSource
	X      int32
	Y      int32
	Z      int32
	Volume float32
	Pitch  float32
	Seed   uint64
}

func (*ClientboundSound) ID() int32 { return packetid.PlayClientboundSound }

func (*ClientboundSound) clientboundPacket() {}

func (p *ClientboundSound) Read(r *buf.Reader) {
	p.Sound = registry.ReadHolder[registry.SoundEvent](r, core.ReadCustomSound)
	p.Source = core.ReadSoundSource(r)
	p.X = r.I32()
	p.Y = r.I32()
	p.Z = r.I32()
	p.Volume = r.F32()
	p.Pitch = r.F32()
	p.Seed = r.U64()
}

func (p *ClientboundSound) Write(w *buf.Writer) {
	registry.WriteHolder(w, p.Sound, core.WriteCustomSound)
	core.WriteSoundSource(w, p.Source)
	w.I32(p.X)
	w.I32(p.Y)
	w.I32(p.Z)
	w.F32(p.Volume)
	w.F32(p.Pitch)
	w.U64(p.Seed)
}
