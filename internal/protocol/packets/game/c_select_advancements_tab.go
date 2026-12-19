package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSelectAdvancementsTab struct {
	Tab *core.Identifier
}

func (*ClientboundSelectAdvancementsTab) ID() int32 {
	return packetid.PlayClientboundSelectAdvancementsTab
}

func (*ClientboundSelectAdvancementsTab) clientboundPacket() {}

func (p *ClientboundSelectAdvancementsTab) Read(r *buf.Reader) {
	p.Tab = buf.Option(r, core.ReadIdentifier)
}

func (p *ClientboundSelectAdvancementsTab) Write(w *buf.Writer) {
	buf.WriteOption(w, p.Tab, core.WriteIdentifier)
}
