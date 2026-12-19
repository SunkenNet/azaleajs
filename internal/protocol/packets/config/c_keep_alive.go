package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundKeepAlive struct {
	KeepAliveID uint64
}

func (*ClientboundKeepAlive) ID() int32 { return packetid.ConfigurationClientboundKeepAlive }

func (*ClientboundKeepAlive) clientboundPacket() {}

func (p *ClientboundKeepAlive) Read(r *buf.Reader) {
	p.KeepAliveID = r.U64()
}

func (p *ClientboundKeepAlive) Write(w *buf.Writer) {
	w.U64(p.KeepAliveID)
}
