package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundPlayerInfoRemove struct {
	ProfileIds []core.UUID
}

func (*ClientboundPlayerInfoRemove) ID() int32 { return packetid.PlayClientboundPlayerInfoRemove }

func (*ClientboundPlayerInfoRemove) clientboundPacket() {}

func (p *ClientboundPlayerInfoRemove) Read(r *buf.Reader) {
	p.ProfileIds = buf.List(r, core.ReadUUID)
}

func (p *ClientboundPlayerInfoRemove) Write(w *buf.Writer) {
	buf.WriteList(w, p.ProfileIds, core.WriteUUID)
}
