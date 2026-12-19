package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundUpdateEnabledFeatures struct {
	Features []core.Identifier
}

func (*ClientboundUpdateEnabledFeatures) ID() int32 {
	return packetid.ConfigurationClientboundUpdateEnabledFeatures
}

func (*ClientboundUpdateEnabledFeatures) clientboundPacket() {}

func (p *ClientboundUpdateEnabledFeatures) Read(r *buf.Reader) {
	p.Features = buf.List(r, core.ReadIdentifier)
}

func (p *ClientboundUpdateEnabledFeatures) Write(w *buf.Writer) {
	buf.WriteList(w, p.Features, core.WriteIdentifier)
}
