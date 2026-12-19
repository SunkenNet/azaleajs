package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundSelectTrade struct {
	Item uint32
}

func (*ServerboundSelectTrade) ID() int32 { return packetid.PlayServerboundSelectTrade }

func (*ServerboundSelectTrade) serverboundPacket() {}

func (p *ServerboundSelectTrade) Read(r *buf.Reader) {
	p.Item = r.VarU32()
}

func (p *ServerboundSelectTrade) Write(w *buf.Writer) {
	w.VarU32(p.Item)
}
