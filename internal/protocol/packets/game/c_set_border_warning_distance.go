package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetBorderWarningDistance struct {
	WarningBlocks uint32
}

func (*ClientboundSetBorderWarningDistance) ID() int32 {
	return packetid.PlayClientboundSetBorderWarningDistance
}

func (*ClientboundSetBorderWarningDistance) clientboundPacket() {}

func (p *ClientboundSetBorderWarningDistance) Read(r *buf.Reader) {
	p.WarningBlocks = r.VarU32()
}

func (p *ClientboundSetBorderWarningDistance) Write(w *buf.Writer) {
	w.VarU32(p.WarningBlocks)
}
