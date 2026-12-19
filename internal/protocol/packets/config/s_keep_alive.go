package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundKeepAlive struct {
	KeepAliveID uint64
}

func (*ServerboundKeepAlive) ID() int32 { return packetid.ConfigurationServerboundKeepAlive }

func (*ServerboundKeepAlive) serverboundPacket() {}

func (p *ServerboundKeepAlive) Read(r *buf.Reader) {
	p.KeepAliveID = r.U64()
}

func (p *ServerboundKeepAlive) Write(w *buf.Writer) {
	w.U64(p.KeepAliveID)
}
