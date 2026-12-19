package status

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundPongResponse struct {
	Time uint64
}

func (*ClientboundPongResponse) ID() int32 { return packetid.StatusClientboundPongResponse }

func (*ClientboundPongResponse) clientboundPacket() {}

func (p *ClientboundPongResponse) Read(r *buf.Reader) {
	p.Time = r.U64()
}

func (p *ClientboundPongResponse) Write(w *buf.Writer) {
	w.U64(p.Time)
}
