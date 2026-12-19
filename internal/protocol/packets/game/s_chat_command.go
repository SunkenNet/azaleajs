package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundChatCommand struct {
	Command string
}

func (*ServerboundChatCommand) ID() int32 { return packetid.PlayServerboundChatCommand }

func (*ServerboundChatCommand) serverboundPacket() {}

func (p *ServerboundChatCommand) Read(r *buf.Reader) {
	p.Command = r.Text()
}

func (p *ServerboundChatCommand) Write(w *buf.Writer) {
	w.Text(p.Command)
}
