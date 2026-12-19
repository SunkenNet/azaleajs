package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundClearTitles struct {
	ResetTimes bool
}

func (*ClientboundClearTitles) ID() int32 { return packetid.PlayClientboundClearTitles }

func (*ClientboundClearTitles) clientboundPacket() {}

func (p *ClientboundClearTitles) Read(r *buf.Reader) {
	p.ResetTimes = r.Bool()
}

func (p *ClientboundClearTitles) Write(w *buf.Writer) {
	w.Bool(p.ResetTimes)
}
