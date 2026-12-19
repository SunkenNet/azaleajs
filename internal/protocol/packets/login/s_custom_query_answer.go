package login

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundCustomQueryAnswer struct {
	TransactionID uint32
	Data          *[]byte
}

func (*ServerboundCustomQueryAnswer) ID() int32 { return packetid.LoginServerboundCustomQueryAnswer }

func (*ServerboundCustomQueryAnswer) serverboundPacket() {}

func (p *ServerboundCustomQueryAnswer) Read(r *buf.Reader) {
	p.TransactionID = r.VarU32()
	p.Data = buf.Option(r, (*buf.Reader).Rest)
}

func (p *ServerboundCustomQueryAnswer) Write(w *buf.Writer) {
	w.VarU32(p.TransactionID)
	buf.WriteOption(w, p.Data, (*buf.Writer).Raw)
}
