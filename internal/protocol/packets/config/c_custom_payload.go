package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundCustomPayload struct {
	Identifier core.Identifier
	Data       []byte
}

func (*ClientboundCustomPayload) ID() int32 { return packetid.ConfigurationClientboundCustomPayload }

func (*ClientboundCustomPayload) clientboundPacket() {}

func (p *ClientboundCustomPayload) Read(r *buf.Reader) {
	p.Identifier = core.ReadIdentifier(r)
	p.Data = r.Rest()
}

func (p *ClientboundCustomPayload) Write(w *buf.Writer) {
	core.WriteIdentifier(w, p.Identifier)
	w.Raw(p.Data)
}
