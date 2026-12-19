package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/particle"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundLevelParticles struct {
	Particle          particle.Particle
	OverrideLimiter   bool
	AlwaysShow        bool
	Pos               core.Vec3
	XDist             float32
	YDist             float32
	ZDist             float32
	XMaxSpeed         float32
	YMaxSpeed         float32
	ZMaxSpeed         float32
	Count             uint32
	RandomizationKind RandomizationKind
}

func (*ClientboundLevelParticles) ID() int32 { return packetid.PlayClientboundLevelParticles }

func (*ClientboundLevelParticles) clientboundPacket() {}

func (p *ClientboundLevelParticles) Read(r *buf.Reader) {
	p.Particle = particle.ReadParticle(r)
	p.OverrideLimiter = r.Bool()
	p.AlwaysShow = r.Bool()
	p.Pos = core.ReadVec3(r)
	p.XDist = r.F32()
	p.YDist = r.F32()
	p.ZDist = r.F32()
	p.XMaxSpeed = r.F32()
	p.YMaxSpeed = r.F32()
	p.ZMaxSpeed = r.F32()
	p.Count = r.VarU32()
	p.RandomizationKind = common.ReadEnum[RandomizationKind](r, 3)
}

func (p *ClientboundLevelParticles) Write(w *buf.Writer) {
	particle.WriteParticle(w, p.Particle)
	w.Bool(p.OverrideLimiter)
	w.Bool(p.AlwaysShow)
	core.WriteVec3(w, p.Pos)
	w.F32(p.XDist)
	w.F32(p.YDist)
	w.F32(p.ZDist)
	w.F32(p.XMaxSpeed)
	w.F32(p.YMaxSpeed)
	w.F32(p.ZMaxSpeed)
	w.VarU32(p.Count)
	w.VarU32(uint32(p.RandomizationKind))
}

type RandomizationKind int32

const (
	RandomizationKindDefault RandomizationKind = iota
	RandomizationKindAlternative
	RandomizationKindAlternativeWithSpeed
)
