package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundCommandSuggestion struct {
	RequestID uint32
	Command   string
}

func (*ServerboundCommandSuggestion) ID() int32 { return packetid.PlayServerboundCommandSuggestion }

func (*ServerboundCommandSuggestion) serverboundPacket() {}

func (p *ServerboundCommandSuggestion) Read(r *buf.Reader) {
	p.RequestID = r.VarU32()
	p.Command = r.Text()
}

func (p *ServerboundCommandSuggestion) Write(w *buf.Writer) {
	w.VarU32(p.RequestID)
	w.Text(p.Command)
}
