package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/particle"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundExplode struct {
	Center            core.Vec3
	Radius            float32
	BlockCount        int32
	PlayerKnockback   *core.Vec3
	ExplosionParticle particle.Particle
	ExplosionSound    registry.Holder[registry.SoundEvent, core.CustomSound]
	BlockParticles    []WeightedParticle
	PlaySound         bool
}

func (*ClientboundExplode) ID() int32 { return packetid.PlayClientboundExplode }

func (*ClientboundExplode) clientboundPacket() {}

func (p *ClientboundExplode) Read(r *buf.Reader) {
	p.Center = core.ReadVec3(r)
	p.Radius = r.F32()
	p.BlockCount = r.I32()
	p.PlayerKnockback = buf.Option(r, core.ReadVec3)
	p.ExplosionParticle = particle.ReadParticle(r)
	p.ExplosionSound = registry.ReadHolder[registry.SoundEvent](r, core.ReadCustomSound)
	p.BlockParticles = buf.List(r, ReadWeightedParticle)
	p.PlaySound = r.Bool()
}

func (p *ClientboundExplode) Write(w *buf.Writer) {
	core.WriteVec3(w, p.Center)
	w.F32(p.Radius)
	w.I32(p.BlockCount)
	buf.WriteOption(w, p.PlayerKnockback, core.WriteVec3)
	particle.WriteParticle(w, p.ExplosionParticle)
	registry.WriteHolder(w, p.ExplosionSound, core.WriteCustomSound)
	buf.WriteList(w, p.BlockParticles, WriteWeightedParticle)
	w.Bool(p.PlaySound)
}

type ExplosionParticleInfo struct {
	Particle particle.Particle
	Scaling  float32
	Speed    float32
}

func ReadExplosionParticleInfo(r *buf.Reader) ExplosionParticleInfo {
	return ExplosionParticleInfo{
		Particle: particle.ReadParticle(r),
		Scaling:  r.F32(),
		Speed:    r.F32(),
	}
}

func WriteExplosionParticleInfo(w *buf.Writer, v ExplosionParticleInfo) {
	particle.WriteParticle(w, v.Particle)
	w.F32(v.Scaling)
	w.F32(v.Speed)
}

// WeightedParticle is azalea's Weighted<ExplosionParticleInfo>.
type WeightedParticle struct {
	Value  ExplosionParticleInfo
	Weight int32
}

func ReadWeightedParticle(r *buf.Reader) WeightedParticle {
	return WeightedParticle{Value: ReadExplosionParticleInfo(r), Weight: r.VarInt()}
}

func WriteWeightedParticle(w *buf.Writer, v WeightedParticle) {
	WriteExplosionParticleInfo(w, v.Value)
	w.VarInt(v.Weight)
}
