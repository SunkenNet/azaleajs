package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetExperience struct {
	ExperienceProgress float32
	ExperienceLevel    uint32
	TotalExperience    uint32
}

func (*ClientboundSetExperience) ID() int32 { return packetid.PlayClientboundSetExperience }

func (*ClientboundSetExperience) clientboundPacket() {}

func (p *ClientboundSetExperience) Read(r *buf.Reader) {
	p.ExperienceProgress = r.F32()
	p.ExperienceLevel = r.VarU32()
	p.TotalExperience = r.VarU32()
}

func (p *ClientboundSetExperience) Write(w *buf.Writer) {
	w.F32(p.ExperienceProgress)
	w.VarU32(p.ExperienceLevel)
	w.VarU32(p.TotalExperience)
}
