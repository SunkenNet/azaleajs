package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundPlayerPosition struct {
	TeleportID uint32
	Change     core.PositionMoveRotation
	Relative   core.RelativeMovements
}

func (*ClientboundPlayerPosition) ID() int32 { return packetid.PlayClientboundPlayerPosition }

func (*ClientboundPlayerPosition) clientboundPacket() {}

func (p *ClientboundPlayerPosition) Read(r *buf.Reader) {
	p.TeleportID = r.VarU32()
	p.Change = core.ReadPositionMoveRotation(r)
	p.Relative = core.ReadRelativeMovements(r)
}

func (p *ClientboundPlayerPosition) Write(w *buf.Writer) {
	w.VarU32(p.TeleportID)
	core.WritePositionMoveRotation(w, p.Change)
	core.WriteRelativeMovements(w, p.Relative)
}
