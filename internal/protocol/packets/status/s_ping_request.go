package status

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundPingRequest struct {
	Time uint64
}

func (*ServerboundPingRequest) ID() int32 { return packetid.StatusServerboundPingRequest }

func (*ServerboundPingRequest) serverboundPacket() {}

func (p *ServerboundPingRequest) Read(r *buf.Reader) {
	p.Time = r.U64()
}

func (p *ServerboundPingRequest) Write(w *buf.Writer) {
	w.U64(p.Time)
}
