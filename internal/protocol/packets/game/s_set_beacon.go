package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundSetBeacon struct {
	Primary   *uint32
	Secondary *uint32
}

func (*ServerboundSetBeacon) ID() int32 { return packetid.PlayServerboundSetBeacon }

func (*ServerboundSetBeacon) serverboundPacket() {}

func (p *ServerboundSetBeacon) Read(r *buf.Reader) {
	p.Primary = buf.Option(r, (*buf.Reader).VarU32)
	p.Secondary = buf.Option(r, (*buf.Reader).VarU32)
}

func (p *ServerboundSetBeacon) Write(w *buf.Writer) {
	buf.WriteOption(w, p.Primary, (*buf.Writer).VarU32)
	buf.WriteOption(w, p.Secondary, (*buf.Writer).VarU32)
}
