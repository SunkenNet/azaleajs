package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundTransfer struct {
	Host string
	Port uint32
}

func (*ClientboundTransfer) ID() int32 { return packetid.ConfigurationClientboundTransfer }

func (*ClientboundTransfer) clientboundPacket() {}

func (p *ClientboundTransfer) Read(r *buf.Reader) {
	p.Host = r.Text()
	p.Port = r.VarU32()
}

func (p *ClientboundTransfer) Write(w *buf.Writer) {
	w.Text(p.Host)
	w.VarU32(p.Port)
}
