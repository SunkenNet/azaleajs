package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundCookieRequest struct {
	Key core.Identifier
}

func (*ClientboundCookieRequest) ID() int32 { return packetid.ConfigurationClientboundCookieRequest }

func (*ClientboundCookieRequest) clientboundPacket() {}

func (p *ClientboundCookieRequest) Read(r *buf.Reader) {
	p.Key = core.ReadIdentifier(r)
}

func (p *ClientboundCookieRequest) Write(w *buf.Writer) {
	core.WriteIdentifier(w, p.Key)
}
