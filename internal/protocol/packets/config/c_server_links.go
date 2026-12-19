package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundServerLinks struct {
	Links []common.ServerLinkEntry
}

func (*ClientboundServerLinks) ID() int32 { return packetid.ConfigurationClientboundServerLinks }

func (*ClientboundServerLinks) clientboundPacket() {}

func (p *ClientboundServerLinks) Read(r *buf.Reader) {
	p.Links = buf.List(r, common.ReadServerLinkEntry)
}

func (p *ClientboundServerLinks) Write(w *buf.Writer) {
	buf.WriteList(w, p.Links, common.WriteServerLinkEntry)
}
