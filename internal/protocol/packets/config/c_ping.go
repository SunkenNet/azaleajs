package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundPing struct {
	PingID uint32
}

func (*ClientboundPing) ID() int32 { return packetid.ConfigurationClientboundPing }

func (*ClientboundPing) clientboundPacket() {}

func (p *ClientboundPing) Read(r *buf.Reader) {
	p.PingID = r.U32()
}

func (p *ClientboundPing) Write(w *buf.Writer) {
	w.U32(p.PingID)
}
