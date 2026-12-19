package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundSetScore struct {
	Owner         string
	ObjectiveName string
	Score         uint32
	Display       chat.FormattedText
	NumberFormat  common.NumberFormat
}

func (*ClientboundSetScore) ID() int32 { return packetid.PlayClientboundSetScore }

func (*ClientboundSetScore) clientboundPacket() {}

func (p *ClientboundSetScore) Read(r *buf.Reader) {
	p.Owner = r.Text()
	p.ObjectiveName = r.Text()
	p.Score = r.VarU32()
	p.Display = common.ReadNilable(r, chat.Read)
	p.NumberFormat = common.ReadNilable(r, common.ReadNumberFormat)
}

func (p *ClientboundSetScore) Write(w *buf.Writer) {
	w.Text(p.Owner)
	w.Text(p.ObjectiveName)
	w.VarU32(p.Score)
	common.WriteNilable(w, p.Display, chat.Write)
	common.WriteNilable(w, p.NumberFormat, common.WriteNumberFormat)
}
