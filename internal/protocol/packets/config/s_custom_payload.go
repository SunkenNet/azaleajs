package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundCustomPayload struct {
	Identifier core.Identifier
	Data       []byte
}

func (*ServerboundCustomPayload) ID() int32 { return packetid.ConfigurationServerboundCustomPayload }

func (*ServerboundCustomPayload) serverboundPacket() {}

func (p *ServerboundCustomPayload) Read(r *buf.Reader) {
	p.Identifier = core.ReadIdentifier(r)
	p.Data = r.Rest()
}

func (p *ServerboundCustomPayload) Write(w *buf.Writer) {
	core.WriteIdentifier(w, p.Identifier)
	w.Raw(p.Data)
}
