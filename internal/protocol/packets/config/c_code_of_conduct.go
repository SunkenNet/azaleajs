package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundCodeOfConduct struct {
	CodeOfConduct string
}

func (*ClientboundCodeOfConduct) ID() int32 { return packetid.ConfigurationClientboundCodeOfConduct }

func (*ClientboundCodeOfConduct) clientboundPacket() {}

func (p *ClientboundCodeOfConduct) Read(r *buf.Reader) {
	p.CodeOfConduct = r.Text()
}

func (p *ClientboundCodeOfConduct) Write(w *buf.Writer) {
	w.Text(p.CodeOfConduct)
}
