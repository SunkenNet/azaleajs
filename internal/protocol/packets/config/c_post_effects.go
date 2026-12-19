package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundPostEffects struct {
	PostEffects []core.Identifier
}

func (*ClientboundPostEffects) ID() int32 { return packetid.ConfigurationClientboundPostEffects }

func (*ClientboundPostEffects) clientboundPacket() {}

func (p *ClientboundPostEffects) Read(r *buf.Reader) {
	p.PostEffects = buf.List(r, core.ReadIdentifier)
}

func (p *ClientboundPostEffects) Write(w *buf.Writer) {
	buf.WriteList(w, p.PostEffects, core.WriteIdentifier)
}
