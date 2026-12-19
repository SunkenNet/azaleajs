package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetSubtitleText struct {
	Text chat.FormattedText
}

func (*ClientboundSetSubtitleText) ID() int32 { return packetid.PlayClientboundSetSubtitleText }

func (*ClientboundSetSubtitleText) clientboundPacket() {}

func (p *ClientboundSetSubtitleText) Read(r *buf.Reader) {
	p.Text = chat.Read(r)
}

func (p *ClientboundSetSubtitleText) Write(w *buf.Writer) {
	chat.Write(w, p.Text)
}
