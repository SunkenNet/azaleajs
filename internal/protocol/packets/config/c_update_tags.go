package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundUpdateTags struct {
	Tags common.TagMap
}

func (*ClientboundUpdateTags) ID() int32 { return packetid.ConfigurationClientboundUpdateTags }

func (*ClientboundUpdateTags) clientboundPacket() {}

func (p *ClientboundUpdateTags) Read(r *buf.Reader) {
	p.Tags = common.ReadTagMap(r)
}

func (p *ClientboundUpdateTags) Write(w *buf.Writer) {
	common.WriteTagMap(w, p.Tags)
}
