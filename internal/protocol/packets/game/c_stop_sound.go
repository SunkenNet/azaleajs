package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundStopSound struct {
	Source *core.SoundSource
	Name   *core.Identifier
}

func (*ClientboundStopSound) ID() int32 { return packetid.PlayClientboundStopSound }

func (*ClientboundStopSound) clientboundPacket() {}

// Read reads two flag bits, then the source and the name each flag marks.
func (p *ClientboundStopSound) Read(r *buf.Reader) {
	set := core.ReadFixedBitSet(r, 2)
	if set.Index(0) {
		source := core.ReadSoundSource(r)
		p.Source = &source
	}
	if set.Index(1) {
		name := core.ReadIdentifier(r)
		p.Name = &name
	}
}

func (p *ClientboundStopSound) Write(w *buf.Writer) {
	common.WriteFlags(w, p.Source != nil, p.Name != nil)
	if p.Source != nil {
		core.WriteSoundSource(w, *p.Source)
	}
	if p.Name != nil {
		core.WriteIdentifier(w, *p.Name)
	}
}
