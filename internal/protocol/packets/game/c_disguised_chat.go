package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundDisguisedChat struct {
	Message  chat.FormattedText
	ChatType ChatTypeBound
}

func (*ClientboundDisguisedChat) ID() int32 { return packetid.PlayClientboundDisguisedChat }

func (*ClientboundDisguisedChat) clientboundPacket() {}

func (p *ClientboundDisguisedChat) Read(r *buf.Reader) {
	p.Message = chat.Read(r)
	p.ChatType = ReadChatTypeBound(r)
}

func (p *ClientboundDisguisedChat) Write(w *buf.Writer) {
	chat.Write(w, p.Message)
	WriteChatTypeBound(w, p.ChatType)
}
