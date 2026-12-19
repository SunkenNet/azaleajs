package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSystemChat struct {
	Content chat.FormattedText
	Overlay bool
}

func (*ClientboundSystemChat) ID() int32 { return packetid.PlayClientboundSystemChat }

func (*ClientboundSystemChat) clientboundPacket() {}

func (p *ClientboundSystemChat) Read(r *buf.Reader) {
	p.Content = chat.Read(r)
	p.Overlay = r.Bool()
}

func (p *ClientboundSystemChat) Write(w *buf.Writer) {
	chat.Write(w, p.Content)
	w.Bool(p.Overlay)
}
