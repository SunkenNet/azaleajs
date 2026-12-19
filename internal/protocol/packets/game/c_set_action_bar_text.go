package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetActionBarText struct {
	Text chat.FormattedText
}

func (*ClientboundSetActionBarText) ID() int32 { return packetid.PlayClientboundSetActionBarText }

func (*ClientboundSetActionBarText) clientboundPacket() {}

func (p *ClientboundSetActionBarText) Read(r *buf.Reader) {
	p.Text = chat.Read(r)
}

func (p *ClientboundSetActionBarText) Write(w *buf.Writer) {
	chat.Write(w, p.Text)
}
