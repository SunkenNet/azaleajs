package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundPong struct {
	PingID uint32
}

func (*ServerboundPong) ID() int32 { return packetid.ConfigurationServerboundPong }

func (*ServerboundPong) serverboundPacket() {}

func (p *ServerboundPong) Read(r *buf.Reader) {
	p.PingID = r.U32()
}

func (p *ServerboundPong) Write(w *buf.Writer) {
	w.U32(p.PingID)
}
