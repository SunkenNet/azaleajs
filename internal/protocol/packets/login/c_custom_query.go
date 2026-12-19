package login

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundCustomQuery struct {
	TransactionID uint32
	Identifier    core.Identifier
	Data          []byte
}

func (*ClientboundCustomQuery) ID() int32 { return packetid.LoginClientboundCustomQuery }

func (*ClientboundCustomQuery) clientboundPacket() {}

func (p *ClientboundCustomQuery) Read(r *buf.Reader) {
	p.TransactionID = r.VarU32()
	p.Identifier = core.ReadIdentifier(r)
	p.Data = r.Rest()
}

func (p *ClientboundCustomQuery) Write(w *buf.Writer) {
	w.VarU32(p.TransactionID)
	core.WriteIdentifier(w, p.Identifier)
	w.Raw(p.Data)
}
