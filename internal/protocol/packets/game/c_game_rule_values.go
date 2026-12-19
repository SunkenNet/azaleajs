package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundGameRuleValues struct {
	Values []buf.Pair[registry.GameRule, string]
}

func (*ClientboundGameRuleValues) ID() int32 { return packetid.PlayClientboundGameRuleValues }

func (*ClientboundGameRuleValues) clientboundPacket() {}

func (p *ClientboundGameRuleValues) Read(r *buf.Reader) {
	p.Values = buf.Map(r, registry.Read[registry.GameRule], (*buf.Reader).Text)
}

func (p *ClientboundGameRuleValues) Write(w *buf.Writer) {
	buf.WriteMap(w, p.Values, registry.Write[registry.GameRule], (*buf.Writer).Text)
}
