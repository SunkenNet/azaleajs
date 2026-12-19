package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundTagQuery struct {
	TransactionID uint32
	Tag           nbt.Tag
}

func (*ClientboundTagQuery) ID() int32 { return packetid.PlayClientboundTagQuery }

func (*ClientboundTagQuery) clientboundPacket() {}

func (p *ClientboundTagQuery) Read(r *buf.Reader) {
	p.TransactionID = r.VarU32()
	p.Tag = nbt.ReadTag(r)
}

func (p *ClientboundTagQuery) Write(w *buf.Writer) {
	w.VarU32(p.TransactionID)
	nbt.WriteTag(w, p.Tag)
}
