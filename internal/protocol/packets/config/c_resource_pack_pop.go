package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundResourcePackPop struct {
	UUID *core.UUID
}

func (*ClientboundResourcePackPop) ID() int32 {
	return packetid.ConfigurationClientboundResourcePackPop
}

func (*ClientboundResourcePackPop) clientboundPacket() {}

func (p *ClientboundResourcePackPop) Read(r *buf.Reader) {
	p.UUID = buf.Option(r, core.ReadUUID)
}

func (p *ClientboundResourcePackPop) Write(w *buf.Writer) {
	buf.WriteOption(w, p.UUID, core.WriteUUID)
}
