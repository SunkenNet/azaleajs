package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundShowDialog struct {
	Dialog *nbt.Compound
}

func (*ClientboundShowDialog) ID() int32 { return packetid.ConfigurationClientboundShowDialog }

func (*ClientboundShowDialog) clientboundPacket() {}

func (p *ClientboundShowDialog) Read(r *buf.Reader) {
	p.Dialog = nbt.ReadRoot(r)
}

func (p *ClientboundShowDialog) Write(w *buf.Writer) {
	nbt.WriteRoot(w, p.Dialog)
}
