package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundSetCommandMinecart struct {
	Entity      uint32
	Command     string
	TrackOutput bool
}

func (*ServerboundSetCommandMinecart) ID() int32 { return packetid.PlayServerboundSetCommandMinecart }

func (*ServerboundSetCommandMinecart) serverboundPacket() {}

func (p *ServerboundSetCommandMinecart) Read(r *buf.Reader) {
	p.Entity = r.VarU32()
	p.Command = r.Text()
	p.TrackOutput = r.Bool()
}

func (p *ServerboundSetCommandMinecart) Write(w *buf.Writer) {
	w.VarU32(p.Entity)
	w.Text(p.Command)
	w.Bool(p.TrackOutput)
}
