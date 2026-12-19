package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetTitleText struct {
	Text chat.FormattedText
}

func (*ClientboundSetTitleText) ID() int32 { return packetid.PlayClientboundSetTitleText }

func (*ClientboundSetTitleText) clientboundPacket() {}

func (p *ClientboundSetTitleText) Read(r *buf.Reader) {
	p.Text = chat.Read(r)
}

func (p *ClientboundSetTitleText) Write(w *buf.Writer) {
	chat.Write(w, p.Text)
}
