package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundChatAck struct {
	Messages uint32
}

func (*ServerboundChatAck) ID() int32 { return packetid.PlayServerboundChatAck }

func (*ServerboundChatAck) serverboundPacket() {}

func (p *ServerboundChatAck) Read(r *buf.Reader) {
	p.Messages = r.VarU32()
}

func (p *ServerboundChatAck) Write(w *buf.Writer) {
	w.VarU32(p.Messages)
}
