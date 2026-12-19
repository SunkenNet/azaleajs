package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundEditBook struct {
	Slot  uint32
	Pages []string
	Title *string
}

func (*ServerboundEditBook) ID() int32 { return packetid.PlayServerboundEditBook }

func (*ServerboundEditBook) serverboundPacket() {}

func (p *ServerboundEditBook) Read(r *buf.Reader) {
	p.Slot = r.VarU32()
	p.Pages = buf.List(r, (*buf.Reader).Text)
	p.Title = buf.Option(r, (*buf.Reader).Text)
}

func (p *ServerboundEditBook) Write(w *buf.Writer) {
	w.VarU32(p.Slot)
	buf.WriteList(w, p.Pages, (*buf.Writer).Text)
	buf.WriteOption(w, p.Title, (*buf.Writer).Text)
}
