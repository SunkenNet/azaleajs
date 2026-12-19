package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundRenameItem struct {
	Name string
}

func (*ServerboundRenameItem) ID() int32 { return packetid.PlayServerboundRenameItem }

func (*ServerboundRenameItem) serverboundPacket() {}

func (p *ServerboundRenameItem) Read(r *buf.Reader) {
	p.Name = r.Text()
}

func (p *ServerboundRenameItem) Write(w *buf.Writer) {
	w.Text(p.Name)
}
