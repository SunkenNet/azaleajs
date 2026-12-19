package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundCookieResponse struct {
	Key     core.Identifier
	Payload *[]byte
}

func (*ServerboundCookieResponse) ID() int32 { return packetid.ConfigurationServerboundCookieResponse }

func (*ServerboundCookieResponse) serverboundPacket() {}

func (p *ServerboundCookieResponse) Read(r *buf.Reader) {
	p.Key = core.ReadIdentifier(r)
	p.Payload = buf.Option(r, (*buf.Reader).ByteArray)
}

func (p *ServerboundCookieResponse) Write(w *buf.Writer) {
	core.WriteIdentifier(w, p.Key)
	buf.WriteOption(w, p.Payload, (*buf.Writer).ByteArray)
}
