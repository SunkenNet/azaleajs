package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundResetScore struct {
	Owner         string
	ObjectiveName *string
}

func (*ClientboundResetScore) ID() int32 { return packetid.PlayClientboundResetScore }

func (*ClientboundResetScore) clientboundPacket() {}

func (p *ClientboundResetScore) Read(r *buf.Reader) {
	p.Owner = r.Text()
	p.ObjectiveName = buf.Option(r, (*buf.Reader).Text)
}

func (p *ClientboundResetScore) Write(w *buf.Writer) {
	w.Text(p.Owner)
	buf.WriteOption(w, p.ObjectiveName, (*buf.Writer).Text)
}
