package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSelectKnownPacks struct {
	KnownPacks []KnownPack
}

func (*ClientboundSelectKnownPacks) ID() int32 {
	return packetid.ConfigurationClientboundSelectKnownPacks
}

func (*ClientboundSelectKnownPacks) clientboundPacket() {}

func (p *ClientboundSelectKnownPacks) Read(r *buf.Reader) {
	p.KnownPacks = buf.List(r, ReadKnownPack)
}

func (p *ClientboundSelectKnownPacks) Write(w *buf.Writer) {
	buf.WriteList(w, p.KnownPacks, WriteKnownPack)
}
