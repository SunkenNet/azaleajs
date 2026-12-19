package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundStoreCookie struct {
	Key     core.Identifier
	Payload []byte
}

func (*ClientboundStoreCookie) ID() int32 { return packetid.ConfigurationClientboundStoreCookie }

func (*ClientboundStoreCookie) clientboundPacket() {}

func (p *ClientboundStoreCookie) Read(r *buf.Reader) {
	p.Key = core.ReadIdentifier(r)
	p.Payload = r.ByteArray()
}

func (p *ClientboundStoreCookie) Write(w *buf.Writer) {
	core.WriteIdentifier(w, p.Key)
	w.ByteArray(p.Payload)
}
